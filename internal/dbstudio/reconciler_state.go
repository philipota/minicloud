package dbstudio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/philipota/minicloud/internal/domain"
	"github.com/philipota/minicloud/internal/store"
)

const reconcilerStateSectionPrefix = "dbstudio-state:"

// connectionLifecycleState records the non-secret identity of a read-only DB
// user provisioned for one projection connection. Passwords are deliberately
// never part of this state.
type connectionLifecycleState struct {
	ResourceUID string `json:"resourceUid"`
	Database    string `json:"database"`
	Username    string `json:"username"`
}

type staleReadOnlyUser struct {
	StateKey string
	Entry    connectionLifecycleState
}

func reconcilerStateSection(tenantUID string) string {
	return reconcilerStateSectionPrefix + strings.TrimSpace(tenantUID)
}

func loadReconcilerState(ctx context.Context, st *store.Store, tenantUID string) (map[string]connectionLifecycleState, int64, error) {
	if st == nil || strings.TrimSpace(tenantUID) == "" {
		return nil, 0, errors.New("dbstudio: store et tenant requis")
	}
	raw, err := st.GetSetting(ctx, reconcilerStateSection(tenantUID))
	if errors.Is(err, store.ErrNotFound) {
		return map[string]connectionLifecycleState{}, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	state := map[string]connectionLifecycleState{}
	if len(raw.Value) > 0 {
		if err := json.Unmarshal(raw.Value, &state); err != nil {
			return nil, 0, fmt.Errorf("dbstudio: état de réconciliation illisible: %w", err)
		}
	}
	if state == nil {
		state = map[string]connectionLifecycleState{}
	}
	return state, raw.Version, nil
}

func saveReconcilerState(ctx context.Context, st *store.Store, tenantUID string, state map[string]connectionLifecycleState, expectVersion int64) error {
	if st == nil || strings.TrimSpace(tenantUID) == "" {
		return errors.New("dbstudio: store et tenant requis")
	}
	if state == nil {
		state = map[string]connectionLifecycleState{}
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return st.UpdateSettingIfVersion(ctx, domain.Setting{
		Section: reconcilerStateSection(tenantUID), Value: raw, UpdatedBy: "dbstudio-reconciler",
	}, expectVersion)
}

func connectionSpecDatabase(conn ConnectionSpec) string {
	if conn.Database != "" {
		return conn.Database
	}
	if value, ok := conn.Definition["database"].(string); ok {
		return value
	}
	return ""
}

func connectionStateFromProjection(connections []ConnectionSpec) map[string]connectionLifecycleState {
	out := make(map[string]connectionLifecycleState, len(connections))
	for _, conn := range connections {
		if strings.TrimSpace(conn.ID) == "" {
			continue
		}
		out[conn.ID] = connectionLifecycleState{
			ResourceUID: conn.ResourceUID,
			Database:    connectionSpecDatabase(conn),
			Username:    ReadOnlyUsernameForConnection(conn.ID),
		}
	}
	return out
}

// computeStaleReadOnlyUsers returns previously recorded users that are no
// longer referenced by the current connection state. An entry is stale when
// its connection disappeared, its identity changed, or its username changed.
func computeStaleReadOnlyUsers(previous, current map[string]connectionLifecycleState) []staleReadOnlyUser {
	if len(previous) == 0 {
		return nil
	}
	active := make(map[string]map[string]bool)
	for _, entry := range current {
		if entry.ResourceUID == "" || entry.Username == "" {
			continue
		}
		if active[entry.ResourceUID] == nil {
			active[entry.ResourceUID] = map[string]bool{}
		}
		active[entry.ResourceUID][entry.Username] = true
	}
	keys := make([]string, 0, len(previous))
	for key := range previous {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]staleReadOnlyUser, 0)
	seen := map[string]bool{}
	for _, key := range keys {
		prev := previous[key]
		if cur, ok := current[key]; ok && cur == prev {
			continue
		}
		prev.ResourceUID = strings.TrimSpace(prev.ResourceUID)
		prev.Database = strings.TrimSpace(prev.Database)
		prev.Username = strings.TrimSpace(prev.Username)
		if prev.ResourceUID == "" || prev.Username == "" {
			continue
		}
		if active[prev.ResourceUID][prev.Username] {
			continue
		}
		identity := prev.ResourceUID + "\x00" + prev.Username
		if seen[identity] {
			continue
		}
		seen[identity] = true
		out = append(out, staleReadOnlyUser{StateKey: key, Entry: prev})
	}
	return out
}

func mergeLifecycleState(current, failed map[string]connectionLifecycleState) map[string]connectionLifecycleState {
	out := make(map[string]connectionLifecycleState, len(current)+len(failed))
	for key, entry := range current {
		out[key] = entry
	}
	if len(failed) == 0 {
		return out
	}
	keys := make([]string, 0, len(failed))
	for key := range failed {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		entry := failed[key]
		target := key
		if target == "" {
			target = entry.ResourceUID + "#" + entry.Username
		}
		if _, exists := out[target]; exists {
			base := target + "#stale-" + entry.Username
			target = base
			for i := 2; ; i++ {
				if _, exists := out[target]; !exists {
					break
				}
				target = fmt.Sprintf("%s-%d", base, i)
			}
		}
		out[target] = entry
	}
	return out
}

func lifecycleStateEqual(a, b map[string]connectionLifecycleState) bool {
	if len(a) != len(b) {
		return false
	}
	for key, entry := range a {
		if other, ok := b[key]; !ok || other != entry {
			return false
		}
	}
	return true
}
