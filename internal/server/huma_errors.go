package server

import (
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

type apiErrorBody struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	Fields    map[string]string `json:"fields,omitempty"`
	RequestID string            `json:"requestId,omitempty"`
}

type apiErrorEnvelope struct {
	Error apiErrorBody `json:"error"`
}

func (s *Server) transformHumaError(ctx huma.Context, status string, v any) (any, error) {
	em, ok := v.(*huma.ErrorModel)
	if !ok {
		return v, nil
	}
	code := humaErrorCodeForStatus(em.Status)
	if code == "" {
		code = "error"
	}
	if status == "401" {
		code = "unauthenticated"
	} else if status == "403" {
		code = "forbidden"
	} else if status == "404" {
		code = "not_found"
	}
	fields := map[string]string{}
	for _, detail := range em.Errors {
		if detail == nil {
			continue
		}
		if detail.Location != "" {
			fields[detail.Location] = detail.Message
		}
	}
	msg := em.Detail
	if msg == "" {
		msg = em.Title
	}
	if msg == "" {
		msg = http.StatusText(em.Status)
	}
	reqID := ""
	if req, _ := humago.Unwrap(ctx); req != nil {
		reqID = requestIDFromContext(req.Context())
		if reqID == "" {
			reqID = req.Header.Get("X-Request-ID")
		}
	}
	out := apiErrorEnvelope{Error: apiErrorBody{Code: code, Message: msg, RequestID: reqID}}
	if len(fields) > 0 {
		out.Error.Fields = fields
	}
	return out, nil
}

func humaErrorCodeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid_request"
	case http.StatusUnauthorized:
		return "unauthenticated"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusConflict:
		return "conflict"
	case http.StatusUnprocessableEntity:
		return "validation_failed"
	case http.StatusTooManyRequests:
		return "rate_limited"
	case http.StatusServiceUnavailable:
		return "unavailable"
	default:
		return "error"
	}
}

// writeHumaError is used by Huma middlewares that abort before reaching a
// typed operation handler.
func (s *Server) writeHumaError(ctx huma.Context, status int, code, message string) {
	reqID := ""
	if req, _ := humago.Unwrap(ctx); req != nil {
		reqID = requestIDFromContext(req.Context())
		if reqID == "" {
			reqID = req.Header.Get("X-Request-ID")
		}
	}
	ctx.SetHeader("Content-Type", "application/json; charset=utf-8")
	ctx.SetStatus(status)
	_ = json.NewEncoder(ctx.BodyWriter()).Encode(apiErrorEnvelope{Error: apiErrorBody{Code: code, Message: message, RequestID: reqID}})
}
