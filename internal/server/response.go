package server

import (
	"encoding/json"
	"net/http"
)

type responseEnvelope struct {
	Success   bool           `json:"success"`
	Data      any            `json:"data,omitempty"`
	Error     *responseError `json:"error,omitempty"`
	RequestID string         `json:"requestId,omitempty"`
}

type responseError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeSuccess(writer http.ResponseWriter, status int, data any) {
	writeJSON(writer, status, responseEnvelope{Success: true, Data: data})
}

func writeError(writer http.ResponseWriter, status int, code, message string) {
	writeJSON(writer, status, responseEnvelope{
		Success: false,
		Error: &responseError{
			Code:    code,
			Message: message,
		},
	})
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	if envelope, ok := value.(responseEnvelope); ok {
		envelope.RequestID = writer.Header().Get(requestIDHeader)
		value = envelope
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}
