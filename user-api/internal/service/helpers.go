package service

import (
	"strings"

	"mlrunai/user-api/internal/apperr"
)

// DefaultProjectName is the name of the project created automatically for
// every user.
const DefaultProjectName = "My Workspace"

func notFound(what string) *apperr.Error {
	return apperr.NotFound(strings.ToUpper(what[:1]) + what[1:] + " not found")
}

func trimSpace(s string) string { return strings.TrimSpace(s) }
