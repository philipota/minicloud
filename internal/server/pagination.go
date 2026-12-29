package server

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

const (
	defaultPageLimit = 50
	maxPageLimit     = 200
)

// pageRequest is the opt-in pagination contract used by list endpoints.
// When Enabled is false (no limit/cursor/offset query parameter), handlers
// keep their legacy response shape.
type pageRequest struct {
	Enabled bool
	Limit   int
	Offset  int
}

func parsePageRequest(r *http.Request) (pageRequest, error) {
	return parsePageRequestWith(r, "limit", "offset", "cursor")
}

func parsePageRequestWith(r *http.Request, limitKey, offsetKey, cursorKey string) (pageRequest, error) {
	q := r.URL.Query()
	rawLimit := strings.TrimSpace(q.Get(limitKey))
	rawOffset := strings.TrimSpace(q.Get(offsetKey))
	rawCursor := strings.TrimSpace(q.Get(cursorKey))
	if rawLimit == "" && rawOffset == "" && rawCursor == "" {
		return pageRequest{}, nil
	}
	page := pageRequest{Enabled: true, Limit: defaultPageLimit}
	if rawLimit != "" {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || n <= 0 {
			return page, errors.New(limitKey + " invalide")
		}
		if n > maxPageLimit {
			n = maxPageLimit
		}
		page.Limit = n
	}
	if rawCursor != "" {
		offset, err := decodePageCursor(rawCursor)
		if err != nil {
			return page, err
		}
		page.Offset = offset
	} else if rawOffset != "" {
		n, err := strconv.Atoi(rawOffset)
		if err != nil || n < 0 {
			return page, errors.New(offsetKey + " invalide")
		}
		page.Offset = n
	}
	return page, nil
}

func encodePageCursor(offset int) string {
	if offset < 0 {
		offset = 0
	}
	return base64.RawURLEncoding.EncodeToString([]byte("o:" + strconv.Itoa(offset)))
}

func decodePageCursor(raw string) (int, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return 0, errors.New("cursor invalide")
	}
	value := string(decoded)
	if !strings.HasPrefix(value, "o:") {
		return 0, errors.New("cursor invalide")
	}
	n, err := strconv.Atoi(strings.TrimPrefix(value, "o:"))
	if err != nil || n < 0 {
		return 0, errors.New("cursor invalide")
	}
	return n, nil
}

// applyPageMeta adds the opt-in pagination envelope fields to a response map.
func applyPageMeta(resp map[string]any, page pageRequest, count, total int) {
	if !page.Enabled {
		return
	}
	hasMore := page.Offset+count < total
	nextCursor := ""
	if hasMore {
		nextCursor = encodePageCursor(page.Offset + count)
		resp["nextCursor"] = nextCursor
	}
	resp["total"] = total
	resp["hasMore"] = hasMore
	resp["limit"] = page.Limit
	resp["offset"] = page.Offset
	pageMeta := map[string]any{
		"limit":   page.Limit,
		"offset":  page.Offset,
		"total":   total,
		"count":   count,
		"hasMore": hasMore,
	}
	if nextCursor != "" {
		pageMeta["nextCursor"] = nextCursor
	}
	resp["page"] = pageMeta
}

// pageSlice returns the requested window of an in-memory list plus total.
func pageSlice[T any](items []T, page pageRequest) ([]T, int) {
	total := len(items)
	if !page.Enabled {
		return items, total
	}
	if page.Offset >= total {
		return []T{}, total
	}
	end := page.Offset + page.Limit
	if end > total {
		end = total
	}
	return items[page.Offset:end], total
}
