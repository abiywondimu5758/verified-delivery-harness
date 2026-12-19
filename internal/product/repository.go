package product

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// SaveRepository gives every product a local Git home. Builder models receive
// only their prompt; examiner cases never enter this repository.
func SaveRepository(ctx context.Context, root, run, id, order string, program, mold []byte) (string, error) {
	if root == "" || !filepath.IsAbs(root) {
		return "", errors.New("absolute product repository root required")
	}
	dir := repositoryPath(root, run, id)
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
	issueHash := sha256.Sum256([]byte(order))
	issue := hex.EncodeToString(issueHash[:])
	issuePath := "issues/" + issue + ".md"
	for name, data := range map[string][]byte{"program.json": program, "mold.json": mold, issuePath: []byte("Order " + order + " in run " + run + "\n\nImplement client rules from mold.json after the examiner gate passes.\n")} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			return "", err
		}
	}
	if _, err := git("add", "--", "program.json", "mold.json", issuePath); err != nil {
		return "", err
	}
	// A lost push response may retry the same order. Keep the exact commit
	// when the issue and generated files match the current tree.
	if _, err := git("diff", "--cached", "--quiet"); err != nil {
		var status *exec.ExitError
		if !errors.As(err, &status) || status.ExitCode() != 1 {
			return "", errors.New("could not inspect product staged changes")
		}
		if _, err := git("commit", "--quiet", "-m", "Implement issue "+issue+" for run "+run); err != nil {
			return "", errors.New("product repository commit failed")
		}
	}
	sha, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	commit := strings.TrimSpace(string(sha))
	if _, err := git("update-ref", releaseRef(commit), commit); err != nil {
		return "", errors.New("could not pin product commit for export")
	}
	return commit, nil
}

func repositoryPath(root, run, id string) string {
	hash := sha256.Sum256([]byte(run + "\x00" + id))
	return filepath.Join(root, hex.EncodeToString(hash[:]))
}

func releaseRef(commit string) string { return "refs/heads/release-" + commit }

var commitID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// ExportBundle streams the pinned commit and its ancestry without moving HEAD.
func ExportBundle(ctx context.Context, root, run, id, commit string, out io.Writer) error {
	if !filepath.IsAbs(root) || !commitID.MatchString(commit) {
		return errors.New("invalid product bundle root or commit")
	}
	dir, ref := repositoryPath(root, run, id), releaseRef(commit)
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--verify", ref)
	tip, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(tip)) != commit {
		return errors.New("product release ref does not match recorded commit")
	}
	cmd = exec.CommandContext(ctx, "git", "-C", dir, "bundle", "create", "-", ref)
	cmd.Stdout = out
	return cmd.Run()
}
