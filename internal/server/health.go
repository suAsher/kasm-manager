package server

import (
	"net/http"
)

type HealthCheck func(*http.Request) error

func healthHandler(check HealthCheck) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		if check != nil {
			if err := check(request); err != nil {
				writeError(writer, http.StatusServiceUnavailable, "UNHEALTHY", "Health check failed")
				return
			}
		}
		writeSuccess(writer, http.StatusOK, map[string]string{"status": "ok"})
	}
}
