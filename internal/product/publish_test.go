package product

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type gitHubTransport func(*http.Request) (*http.Response, error)

func (f gitHubTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPrivateGitHubPublicationVerifiesExactRelease(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	bare := filepath.Join(t.TempDir(), "fixture.git")
	execute := func(args ...string) []byte {
		t.Helper()
		data, err := exec.CommandContext(ctx, "git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git fixture: %s: %v", data, err)
		}
		return data
	}
	execute("init", "--bare", bare)
	p, err := NewGitHubPublisher("factory-fixture", "test-token")
	if err != nil {
		t.Fatal(err)
	}
	name := "factory-product-" + filepath.Base(repositoryPath(root, "run", "product"))[:32]
	full := "factory-fixture/" + name
	created, private, mismatch := 0, true, false
	p.http.Transport = gitHubTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatal("unexpected API origin or credential")
		}
		code, body := http.StatusOK, fmt.Sprintf(`{"full_name":%q,"private":%t}`, full, private)
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/" + full:
			if created == 0 {
				code, body = 404, "{}"
			}
		case "GET /user":
			body = `{"login":"factory-fixture"}`
		case "POST /user/repos":
			var payload struct {
				Name    string
				Private bool
			}
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Name != name || !payload.Private {
				t.Fatal("repository creation was not scoped to a private product")
			}
			code = http.StatusCreated
			created++
		default:
			t.Fatal("unexpected API path ", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	gitCalls := 0
	p.git = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		gitCalls++
		for i, arg := range args {
			if arg == "https://github.com/"+full+".git" {
				args[i] = bare
			}
		}
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
		if mismatch && args[0] == "ls-remote" {
			return []byte{}, nil
		}
		return out, err
	}
	for _, order := range []string{"first", "change"} {
		sha, err := SaveRepository(ctx, root, "run", "product", order, []byte(`{}`), []byte(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.Publish(ctx, root, "run", "product", sha)
		if err != nil || got != "https://github.com/"+full {
			t.Fatalf("publish %s: url=%q err=%v", order, got, err)
		}
		for _, ref := range []string{"refs/heads/main", releaseRef(sha)} {
			if got := strings.TrimSpace(string(execute("-C", bare, "rev-parse", ref))); got != sha {
				t.Fatalf("remote %s was %s, expected %s", ref, got, sha)
			}
		}
		if order == "change" {
			mismatch = true
			if got, err := p.Publish(ctx, root, "run", "product", sha); err == nil || got != "" {
				t.Fatalf("missing remote refs passed verification")
			}
			private = false
			before := gitCalls
			if got, err := p.Publish(ctx, root, "run", "product", sha); err == nil || got != "" || gitCalls != before+1 {
				t.Fatalf("public destination was not rejected before push")
			}
		}
	}
	if created != 1 {
		t.Fatal("change did not reuse the product repository")
	}
}

// This test deliberately creates one real private repository for synthetic
// artifacts. It never reads a product, database, or Sim Hours credential.
func TestLivePrivateGitHubPublication(t *testing.T) {
	if os.Getenv("FACTORY_LIVE_GITHUB_AUDIT") != "true" {
		t.Skip("live GitHub publication audit requires opt-in")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	p, err := NewGitHubPublisher(os.Getenv("PRODUCT_GITHUB_BOT_OWNER"), os.Getenv("PRODUCT_GITHUB_BOT_TOKEN"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	run := fmt.Sprintf("synthetic-publication-audit-%d", time.Now().UnixNano())
	const id = "synthetic-git-audit"
	var repoURL string
	for index, order := range []string{"synthetic-initial", "synthetic-change"} {
		program := []byte(fmt.Sprintf(`{"fixture_version":%d}`, index+1))
		sha, err := SaveRepository(ctx, root, run, id, order, program, []byte(`{"purpose":"Synthetic GitHub publication verification"}`))
		if err != nil {
			t.Fatal(err)
		}
		url, err := p.Publish(ctx, root, run, id, sha)
		if err != nil {
			t.Fatal(err)
		}
		if index > 0 && url != repoURL {
			t.Fatal("change did not reuse the same private repository")
		}
		repoURL = url
		t.Logf("synthetic_order=%s private_repo=%s exact_remote_commit=%s", order, url, sha)
	}
}
