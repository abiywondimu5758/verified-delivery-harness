package product

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type GitHubPublisher struct {
	owner, token string
	http         *http.Client
	git          func(context.Context, string, ...string) ([]byte, error)
}

var githubLogin = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}$`)

func NewGitHubPublisher(owner, token string) (*GitHubPublisher, error) {
	if !githubLogin.MatchString(owner) || token == "" || strings.IndexFunc(token, func(r rune) bool { return r <= ' ' || r >= 127 }) >= 0 {
		return nil, errors.New("invalid GitHub product bot configuration")
	}
	return &GitHubPublisher{owner: owner, token: token, http: &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

type githubRepository struct {
	FullName string `json:"full_name"`
	Private  bool   `json:"private"`
}

// Publish verifies the local pin, pushes it to a private product repository,
// and reads the exact remote refs before returning the URL.
func (p *GitHubPublisher) Publish(ctx context.Context, root, run, id, commit string) (string, error) {
	if !filepath.IsAbs(root) || !commitID.MatchString(commit) {
		return "", errors.New("invalid root or commit for product publication")
	}
	dir := repositoryPath(root, run, id)
	ref := releaseRef(commit)
	runGit := p.runGit
	if p.git != nil {
		runGit = p.git
	}
	tip, err := runGit(ctx, dir, "rev-parse", "--verify", ref)
	if err != nil || strings.TrimSpace(string(tip)) != commit {
		return "", errors.New("local release ref does not match publication commit")
	}
	name := "factory-product-" + filepath.Base(dir)[:32]
	fullName := p.owner + "/" + name
	if err := p.ensurePrivate(ctx, name, fullName); err != nil {
		return "", err
	}
	repoURL := "https://github.com/" + fullName
	remote := repoURL + ".git"
	// Push the exact object. Never force-push and never push an unpinned branch.
	if _, err := runGit(ctx, dir, "push", "--atomic", "--", remote, commit+":refs/heads/main", commit+":"+ref); err != nil {
		return "", errors.New("GitHub product release push failed")
	}
	refs, err := runGit(ctx, dir, "ls-remote", "--refs", "--", remote, "refs/heads/main", ref)
	if err != nil {
		return "", errors.New("GitHub product release could not be verified")
	}
	verified := map[string]string{}
	for _, line := range strings.Split(string(refs), "\n") {
		if hash, branch, ok := strings.Cut(line, "\t"); ok {
			verified[branch] = hash
		}
	}
	if verified[ref] != commit || verified["refs/heads/main"] != commit {
		return "", errors.New("GitHub product release refs do not match the exact commit")
	}
	return repoURL, nil
}

func (p *GitHubPublisher) ensurePrivate(ctx context.Context, name, fullName string) error {
	apiPath := "/repos/" + fullName
	var repo githubRepository
	status, err := p.request(ctx, http.MethodGet, apiPath, nil, &repo)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		// /user/repos creates under the token's actor. Check that actor first.
		var user struct{ Login string }
		status, err = p.request(ctx, http.MethodGet, "/user", nil, &user)
		if err != nil || status != http.StatusOK || !strings.EqualFold(user.Login, p.owner) {
			return errors.New("GitHub product token does not authenticate as the configured bot")
		}
		body, _ := json.Marshal(map[string]any{"name": name, "private": true, "auto_init": false})
		status, err = p.request(ctx, http.MethodPost, "/user/repos", body, &repo)
		if err != nil {
			return err
		}
		if status == http.StatusUnprocessableEntity {
			// Recover if an earlier create succeeded but its response was lost.
			status, err = p.request(ctx, http.MethodGet, apiPath, nil, &repo)
			if err != nil {
				return err
			}
		}
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return fmt.Errorf("GitHub product repository returned HTTP %d", status)
	}
	if !repo.Private || !strings.EqualFold(repo.FullName, fullName) {
		return errors.New("GitHub did not confirm the expected private product repository")
	}
	return nil
}

func (p *GitHubPublisher) request(ctx context.Context, method, path string, body []byte, result any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, "https://api.github.com"+path, bytes.NewReader(body))
	if err != nil {
		return 0, errors.New("could not build GitHub product request")
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := p.http.Do(req)
	if err != nil {
		return 0, errors.New("GitHub product API request failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 300 {
		if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(result); err != nil {
			return response.StatusCode, errors.New("invalid GitHub product API response")
		}
	}
	return response.StatusCode, nil
}

func (p *GitHubPublisher) runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	// Scope auth to GitHub, keep credentials out of argv, and reject redirects.
	auth := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + p.token))
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_COUNT=4",
		"GIT_CONFIG_KEY_0=http.https://github.com/.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+auth,
		"GIT_CONFIG_KEY_1=http.followRedirects", "GIT_CONFIG_VALUE_1=false",
		"GIT_CONFIG_KEY_2=credential.helper", "GIT_CONFIG_VALUE_2=",
		"GIT_CONFIG_KEY_3=core.hooksPath", "GIT_CONFIG_VALUE_3=/dev/null")
	return cmd.Output()
}
