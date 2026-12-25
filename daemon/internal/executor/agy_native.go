package executor

import "strings"

func validAntigravityProjectID(id string) bool {
	id = explicitProjectID(id)
	return id != "" && !strings.HasPrefix(strings.ToLower(id), "sandbox:")
}
