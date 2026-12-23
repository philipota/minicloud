package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	cloudruntime "github.com/philipota/minicloud/internal/runtime"
)

type serviceFileObject struct {
	Content string `json:"content,omitempty"`
	Source  string `json:"source,omitempty"`
	Mode    uint32 `json:"mode,omitempty"`
}

func cleanRelativeServicePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsRune(trimmed, '\x00') || strings.Contains(trimmed, "\\") {
		return "", fmt.Errorf("chemin de fichier invalide: %q", raw)
	}
	if strings.HasPrefix(trimmed, "/") || path.IsAbs(trimmed) {
		return "", fmt.Errorf("chemin de fichier relatif requis: %q", raw)
	}
	clean := path.Clean(trimmed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("chemin de fichier hors volume: %q", raw)
	}
	return clean, nil
}

func parseServiceFileMounts(raw json.RawMessage, prefix string) ([]cloudruntime.FileMount, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("spec.files invalide: %w", err)
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	mounts := make([]cloudruntime.FileMount, 0, len(keys))
	for _, key := range keys {
		rel, err := cleanRelativeServicePath(key)
		if err != nil {
			return nil, err
		}
		rawValue := entries[key]
		var content string
		var mode uint32
		var asString string
		if err := json.Unmarshal(rawValue, &asString); err == nil {
			content = asString
		} else {
			var obj serviceFileObject
			if err := json.Unmarshal(rawValue, &obj); err != nil {
				return nil, fmt.Errorf("contenu de fichier %q invalide: %w", key, err)
			}
			if obj.Source != "" {
				return nil, errors.New("spec.files.source n'est pas supporté; utiliser content")
			}
			content = obj.Content
			mode = obj.Mode
		}
		mounts = append(mounts, cloudruntime.FileMount{Path: prefix + rel, Content: content, Mode: mode, Secret: false})
	}
	return mounts, nil
}

func parseWebFiles(raw json.RawMessage) ([]cloudruntime.FileMount, error) {
	return parseServiceFileMounts(raw, "/usr/share/nginx/html/")
}

func parseContainerAppFiles(raw json.RawMessage) ([]cloudruntime.FileMount, error) {
	mounts, err := parseServiceFileMounts(raw, "/")
	if err != nil {
		return nil, err
	}
	return mounts, nil
}
