package product

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveRepositoryLinksChangesToDistinctIssues(t *testing.T) {
	root := t.TempDir()
	for _, order := range []string{"initial", "change"} {
		commit, err := SaveRepository(context.Background(), root, "run-123", "product", order, []byte("{}"), []byte("{}"))
		if err != nil {
			t.Fatal(err)
		}
		dirs, err := filepath.Glob(filepath.Join(root, "*"))
		if err != nil || len(dirs) != 1 {
			t.Fatalf("expected one product repository: %v, %v", dirs, err)
		}
		message, err := exec.Command("git", "-C", dirs[0], "show", "-s", "--format=%s", strings.TrimSpace(commit)).Output()
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.Fields(string(message))
		if len(parts) != 6 || parts[5] != "run-123" {
			t.Fatalf("unexpected commit message %q", message)
		}
		body, err := exec.Command("git", "-C", dirs[0], "show", strings.TrimSpace(commit)+":issues/"+parts[2]+".md").Output()
		if err != nil || !strings.HasPrefix(string(body), "Order "+order+" in run run-123\n") {
			t.Fatalf("commit did not point to its order's issue: %s, %v", body, err)
		}
	}
}
