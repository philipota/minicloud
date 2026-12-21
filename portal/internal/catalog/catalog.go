package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotFound        = errors.New("service not found")
	ErrConflict        = errors.New("service already exists")
	ErrVersionMismatch = errors.New("version mismatch")
	ErrValidation      = errors.New("validation error")

	idPattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{1,47}$`)
	tagPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)
	unitPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9@._-]{0,63}\.service$`)
)

type Service struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Category    string    `json:"category,omitempty"`
	URLPublic   string    `json:"url_public,omitempty"`
	URLInternal string    `json:"url_internal,omitempty"`
	HealthURL   string    `json:"health_url,omitempty"`
	Unit        string    `json:"unit,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type ServiceInput struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	URLPublic   string   `json:"url_public"`
	URLInternal string   `json:"url_internal"`
	HealthURL   string   `json:"health_url"`
	Unit        string   `json:"unit"`
	Tags        []string `json:"tags"`
}

type ServicePatch struct {
	Name        *string   `json:"name"`
	Description *string   `json:"description"`
	Category    *string   `json:"category"`
	URLPublic   *string   `json:"url_public"`
	URLInternal *string   `json:"url_internal"`
	HealthURL   *string   `json:"health_url"`
	Unit        *string   `json:"unit"`
	Tags        *[]string `json:"tags"`
}

type File struct {
	SchemaVersion int       `json:"schema_version"`
	Services      []Service `json:"services"`
}

type SeedFile struct {
	Services []ServiceInput `json:"services"`
}

type ListFilter struct {
	Query    string
	Category string
	Tag      string
	Limit    int
	Offset   int
}

type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "validation error" }
func (e *ValidationError) Unwrap() error { return ErrValidation }

func validateURL(field, value string) string {
	if value == "" {
		return ""
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return field + " doit être une URL http(s) valide"
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return field + " doit utiliser http ou https"
	}
	if u.User != nil {
		return field + " ne doit pas contenir d'identifiants"
	}
	if u.Fragment != "" {
		return field + " ne doit pas contenir de fragment"
	}
	return ""
}

func normalizeInput(in ServiceInput) (ServiceInput, *ValidationError) {
	errs := map[string]string{}
	in.ID = strings.TrimSpace(in.ID)
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Category = strings.TrimSpace(in.Category)
	in.URLPublic = strings.TrimSpace(in.URLPublic)
	in.URLInternal = strings.TrimSpace(in.URLInternal)
	in.HealthURL = strings.TrimSpace(in.HealthURL)
	in.Unit = strings.TrimSpace(in.Unit)

	if in.ID == "" {
		errs["id"] = "id requis"
	} else if !idPattern.MatchString(in.ID) {
		errs["id"] = "id doit matcher ^[a-z][a-z0-9-]{1,47}$"
	}
	if in.Name == "" {
		errs["name"] = "name requis"
	} else if len([]rune(in.Name)) > 120 {
		errs["name"] = "name trop long (120 caractères max)"
	}
	if len([]rune(in.Description)) > 1000 {
		errs["description"] = "description trop longue (1000 caractères max)"
	}
	if len([]rune(in.Category)) > 60 {
		errs["category"] = "category trop longue (60 caractères max)"
	}
	if in.Unit != "" && !unitPattern.MatchString(in.Unit) {
		errs["unit"] = "unit doit être un nom de service systemd (ex. forgejo.service)"
	}
	for field, value := range map[string]string{
		"url_public": in.URLPublic, "url_internal": in.URLInternal, "health_url": in.HealthURL,
	} {
		if msg := validateURL(field, value); msg != "" {
			errs[field] = msg
		}
	}
	seen := map[string]struct{}{}
	tags := make([]string, 0, len(in.Tags))
	for _, raw := range in.Tags {
		tag := strings.ToLower(strings.TrimSpace(raw))
		if tag == "" {
			continue
		}
		if !tagPattern.MatchString(tag) {
			errs["tags"] = "tag invalide: " + raw
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		tags = append(tags, tag)
	}
	if len(tags) > 20 {
		errs["tags"] = "20 tags maximum"
	}
	slices.Sort(tags)
	in.Tags = tags
	if len(errs) > 0 {
		return in, &ValidationError{Fields: errs}
	}
	return in, nil
}

type Store struct {
	path string
	mu   sync.RWMutex
	data File
	now  func() time.Time
}

func NewStore(path string) *Store {
	return &Store{
		path: path,
		data: File{SchemaVersion: 1, Services: []Service{}},
		now:  func() time.Time { return time.Now().UTC() },
	}
}

func loadSeed(seedPath string) ([]ServiceInput, error) {
	raw, err := os.ReadFile(seedPath)
	if err != nil {
		return nil, fmt.Errorf("lecture seed %s: %w", seedPath, err)
	}
	var seed SeedFile
	if err := json.Unmarshal(raw, &seed); err != nil {
		return nil, fmt.Errorf("seed %s invalide: %w", seedPath, err)
	}
	seen := map[string]bool{}
	out := make([]ServiceInput, 0, len(seed.Services))
	for _, in := range seed.Services {
		norm, verr := normalizeInput(in)
		if verr != nil {
			return nil, fmt.Errorf("seed %s: %w", seedPath, verr)
		}
		if seen[norm.ID] {
			return nil, fmt.Errorf("seed %s: id dupliqué %q", seedPath, norm.ID)
		}
		seen[norm.ID] = true
		out = append(out, norm)
	}
	return out, nil
}

func (s *Store) mergeSeedLocked(seed []ServiceInput) bool {
	index := make(map[string]int, len(s.data.Services))
	for i, svc := range s.data.Services {
		index[svc.ID] = i
	}
	changed := false
	for _, seedSvc := range seed {
		if i, ok := index[seedSvc.ID]; ok {
			prev := s.data.Services[i]
			next := prev
			// Le seed est la source de vérité du catalogue en lecture seule :
			// les URLs/descriptions/tags sont propagés sans recréer le service
			// ni écraser ses dates de création/version lorsque rien ne change.
			next.Name = seedSvc.Name
			next.Description = seedSvc.Description
			next.Category = seedSvc.Category
			next.URLPublic = seedSvc.URLPublic
			next.URLInternal = seedSvc.URLInternal
			next.HealthURL = seedSvc.HealthURL
			next.Unit = seedSvc.Unit
			next.Tags = slices.Clone(seedSvc.Tags)
			if !serviceEqual(prev, next) {
				next.Version = prev.Version + 1
				next.UpdatedAt = s.now()
				s.data.Services[i] = next
				changed = true
			}
			continue
		}
		now := s.now()
		s.data.Services = append(s.data.Services, Service{
			ID: seedSvc.ID, Name: seedSvc.Name, Description: seedSvc.Description, Category: seedSvc.Category,
			URLPublic: seedSvc.URLPublic, URLInternal: seedSvc.URLInternal, HealthURL: seedSvc.HealthURL,
			Unit: seedSvc.Unit, Tags: slices.Clone(seedSvc.Tags), Version: 1, CreatedAt: now, UpdatedAt: now,
		})
		index[seedSvc.ID] = len(s.data.Services) - 1
		changed = true
	}
	return changed
}

func serviceEqual(a, b Service) bool {
	return a.ID == b.ID &&
		a.Name == b.Name &&
		a.Description == b.Description &&
		a.Category == b.Category &&
		a.URLPublic == b.URLPublic &&
		a.URLInternal == b.URLInternal &&
		a.HealthURL == b.HealthURL &&
		a.Unit == b.Unit &&
		slices.Equal(a.Tags, b.Tags)
}

func (s *Store) Load(seedPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if raw, err := os.ReadFile(s.path); err == nil {
		var f File
		if err := json.Unmarshal(raw, &f); err != nil {
			return fmt.Errorf("lecture catalogue %s: %w", s.path, err)
		}
		if f.Services == nil {
			f.Services = []Service{}
		}
		if f.SchemaVersion == 0 {
			f.SchemaVersion = 1
		}
		s.data = f
		if seedPath != "" {
			seed, err := loadSeed(seedPath)
			if err != nil {
				return err
			}
			if s.mergeSeedLocked(seed) {
				return s.persistLocked()
			}
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("lecture catalogue %s: %w", s.path, err)
	}

	f := File{SchemaVersion: 1, Services: []Service{}}
	if seedPath != "" {
		seed, err := loadSeed(seedPath)
		if err != nil {
			return err
		}
		for _, norm := range seed {
			now := s.now()
			f.Services = append(f.Services, Service{
				ID: norm.ID, Name: norm.Name, Description: norm.Description, Category: norm.Category,
				URLPublic: norm.URLPublic, URLInternal: norm.URLInternal, HealthURL: norm.HealthURL,
				Unit: norm.Unit, Tags: norm.Tags, Version: 1, CreatedAt: now, UpdatedAt: now,
			})
		}
	}
	s.data = f
	return s.persistLocked()
}

func (s *Store) persistLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(dir, ".portal-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func (s *Store) List(filter ListFilter) ([]Service, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q := strings.ToLower(strings.TrimSpace(filter.Query))
	tag := strings.ToLower(strings.TrimSpace(filter.Tag))
	category := strings.ToLower(strings.TrimSpace(filter.Category))
	out := make([]Service, 0, len(s.data.Services))
	for _, svc := range s.data.Services {
		if category != "" && strings.ToLower(svc.Category) != category {
			continue
		}
		if tag != "" && !slices.Contains(svc.Tags, tag) {
			continue
		}
		if q != "" {
			haystack := strings.ToLower(strings.Join([]string{
				svc.ID, svc.Name, svc.Description, svc.Category, strings.Join(svc.Tags, " "),
			}, " "))
			if !strings.Contains(haystack, q) {
				continue
			}
		}
		out = append(out, cloneService(svc))
	}
	total := len(out)
	slices.SortFunc(out, func(a, b Service) int {
		if a.Category != b.Category {
			return strings.Compare(strings.ToLower(a.Category), strings.ToLower(b.Category))
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if filter.Limit > 0 {
		offset := max(filter.Offset, 0)
		if offset >= len(out) {
			return []Service{}, total
		}
		end := min(offset+filter.Limit, len(out))
		out = out[offset:end]
	}
	return out, total
}

func cloneService(svc Service) Service {
	cp := svc
	cp.Tags = slices.Clone(svc.Tags)
	return cp
}

func (s *Store) Get(id string) (Service, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, svc := range s.data.Services {
		if svc.ID == id {
			return cloneService(svc), nil
		}
	}
	return Service{}, ErrNotFound
}

func (s *Store) Create(in ServiceInput, ifMatch int64) (Service, error) {
	norm, verr := normalizeInput(in)
	if verr != nil {
		return Service{}, verr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, svc := range s.data.Services {
		if svc.ID == norm.ID {
			return Service{}, ErrConflict
		}
	}
	if ifMatch > 0 {
		return Service{}, ErrVersionMismatch
	}
	now := s.now()
	svc := Service{
		ID: norm.ID, Name: norm.Name, Description: norm.Description, Category: norm.Category,
		URLPublic: norm.URLPublic, URLInternal: norm.URLInternal, HealthURL: norm.HealthURL,
		Unit: norm.Unit, Tags: norm.Tags, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	s.data.Services = append(s.data.Services, svc)
	if err := s.persistLocked(); err != nil {
		s.data.Services = s.data.Services[:len(s.data.Services)-1]
		return Service{}, err
	}
	return cloneService(svc), nil
}

func (s *Store) Update(id string, in ServiceInput, ifMatch int64) (Service, error) {
	in.ID = id
	norm, verr := normalizeInput(in)
	if verr != nil {
		return Service{}, verr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Services {
		if s.data.Services[i].ID != id {
			continue
		}
		if ifMatch > 0 && ifMatch != s.data.Services[i].Version {
			return Service{}, ErrVersionMismatch
		}
		prev := s.data.Services[i]
		now := s.now()
		s.data.Services[i] = Service{
			ID: norm.ID, Name: norm.Name, Description: norm.Description, Category: norm.Category,
			URLPublic: norm.URLPublic, URLInternal: norm.URLInternal, HealthURL: norm.HealthURL,
			Unit: norm.Unit, Tags: norm.Tags, Version: prev.Version + 1, CreatedAt: prev.CreatedAt, UpdatedAt: now,
		}
		if err := s.persistLocked(); err != nil {
			s.data.Services[i] = prev
			return Service{}, err
		}
		return cloneService(s.data.Services[i]), nil
	}
	return Service{}, ErrNotFound
}

func (s *Store) Patch(id string, patch ServicePatch, ifMatch int64) (Service, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Services {
		svc := s.data.Services[i]
		if svc.ID != id {
			continue
		}
		if ifMatch > 0 && ifMatch != svc.Version {
			return Service{}, ErrVersionMismatch
		}
		in := ServiceInput{
			ID: svc.ID, Name: svc.Name, Description: svc.Description, Category: svc.Category,
			URLPublic: svc.URLPublic, URLInternal: svc.URLInternal, HealthURL: svc.HealthURL,
			Unit: svc.Unit, Tags: svc.Tags,
		}
		if patch.Name != nil {
			in.Name = *patch.Name
		}
		if patch.Description != nil {
			in.Description = *patch.Description
		}
		if patch.Category != nil {
			in.Category = *patch.Category
		}
		if patch.URLPublic != nil {
			in.URLPublic = *patch.URLPublic
		}
		if patch.URLInternal != nil {
			in.URLInternal = *patch.URLInternal
		}
		if patch.HealthURL != nil {
			in.HealthURL = *patch.HealthURL
		}
		if patch.Unit != nil {
			in.Unit = *patch.Unit
		}
		if patch.Tags != nil {
			in.Tags = *patch.Tags
		}
		norm, verr := normalizeInput(in)
		if verr != nil {
			return Service{}, verr
		}
		prev := svc
		now := s.now()
		s.data.Services[i] = Service{
			ID: norm.ID, Name: norm.Name, Description: norm.Description, Category: norm.Category,
			URLPublic: norm.URLPublic, URLInternal: norm.URLInternal, HealthURL: norm.HealthURL,
			Unit: norm.Unit, Tags: norm.Tags, Version: prev.Version + 1, CreatedAt: prev.CreatedAt, UpdatedAt: now,
		}
		if err := s.persistLocked(); err != nil {
			s.data.Services[i] = prev
			return Service{}, err
		}
		return cloneService(s.data.Services[i]), nil
	}
	return Service{}, ErrNotFound
}

func (s *Store) Delete(id string, ifMatch int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Services {
		if s.data.Services[i].ID != id {
			continue
		}
		if ifMatch > 0 && ifMatch != s.data.Services[i].Version {
			return ErrVersionMismatch
		}
		prev := slices.Clone(s.data.Services)
		s.data.Services = append(s.data.Services[:i], s.data.Services[i+1:]...)
		if err := s.persistLocked(); err != nil {
			s.data.Services = prev
			return err
		}
		return nil
	}
	return ErrNotFound
}
