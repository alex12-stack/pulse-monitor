package main

import (
	"encoding/json"
	"net/http"
)

type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type APIErrorResponse struct {
	Error APIError `json:"error"`
}

func writeJSONError(
	w http.ResponseWriter,
	status int,
	code string,
	message string,
) {
	response := APIErrorResponse{Error: APIError{Code: code, Message: message}}

	w.Header().Set("Content-Type", "application/json")

	w.WriteHeader(status)

	json.NewEncoder(w).Encode(response)
}
