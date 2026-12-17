package product

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

// SaveRepository gives every product a local Git home. Builder models receive
// only their prompt; examiner cases never enter this repository.
func SaveRepository(ctx context.Context, root, run, id string, program, mold []byte) (string, error) {
	if root == "" || !filepath.IsAbs(root) {
		return "", errors.New("absolute product repository root required")
	}
	h := sha256.Sum256([]byte(run + "\x00" + id))
	dir := filepath.Join(root, hex.EncodeToString(h[:]))
	if err := os.MkdirAll(filepath.Join(dir, "issues"), 0700); err != nil {
		return "", err
	}
	git := func(args ...string) ([]byte, error) {
		base := []string{"-c", "core.hooksPath=/dev/null", "-c", "user.name=Factory Builder", "-c", "user.email=factory@localhost", "-C", dir}
		cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0")
		return cmd.Output()
	}
	if _, err := git("init", "--quiet"); err != nil {
		return "", errors.New("product repository initialization failed")
	}
	for name, data := range map[string][]byte{"program.json": program, "mold.json": mold, "issues/001.md": []byte("Implement client rules from mold.json; release only after examiner gate passes.\n")} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			return "", err
		}
	}
	if _, err := git("add", "--", "program.json", "mold.json", "issues/001.md"); err != nil {
		return "", err
	}
	if _, err := git("commit", "--quiet", "--allow-empty", "-m", "Implement #001 for run "+run); err != nil {
		return "", errors.New("product repository commit failed")
	}
	sha, err := git("rev-parse", "HEAD")
	return string(sha), err
}
