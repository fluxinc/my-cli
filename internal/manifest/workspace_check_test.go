package manifest

import (
	"strings"
	"testing"
)

func TestValidateWorkspaceCheckInterval(t *testing.T) {
	for _, value := range []string{"", "off", "0", "0s", "90m", "soon", "-5m"} {
		t.Run(value, func(t *testing.T) {
			result := ValidateDocument("", Document{
				ManifestVersion: 1,
				Organization:    Organization{ID: "acme", Name: "Acme"},
				Sync:            SyncPolicy{WorkspaceCheckInterval: value},
			})
			switch value {
			case "soon", "-5m":
				if len(result.Errors) != 1 || !strings.Contains(result.Errors[0], "sync.workspace_check_interval") {
					t.Fatalf("unexpected validation errors: %v", result.Errors)
				}
			default:
				if len(result.Errors) != 0 {
					t.Fatalf("unexpected validation errors: %v", result.Errors)
				}
			}
		})
	}
}
