package upgrade

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A staged copy of this test executable stands in for a release on the native OS.
func init() {
	if v := os.Getenv("DISCORD_UPGRADE_TEST_VERSION"); v != "" && len(os.Args) == 2 && os.Args[1] == "-version" {
		if marker := os.Getenv("DISCORD_UPGRADE_TEST_MARKER"); marker != "" {
			if err := os.WriteFile(marker, []byte(v), 0600); err != nil {
				os.Exit(2)
			}
		}
		fmt.Printf("discord-bot %s (%s/%s, fixture)\n", v, runtime.GOOS, runtime.GOARCH)
		os.Exit(0)
	}
}

func TestAttestationChecksStagedBytesBeforeCandidateExec(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(body)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/v1.2.0", http.StatusFound)
		case "/releases/tag/v1.2.0":
		case "/releases/download/v1.2.0/SHA256SUMS":
			fmt.Fprintf(w, "%x  %s\n", digest, binaryName())
		case "/releases/download/v1.2.0/" + binaryName():
			w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	for _, reject := range []bool{true, false} {
		t.Run(map[bool]string{true: "bad provenance", false: "verified provenance"}[reject], func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "candidate-executed")
			t.Setenv("DISCORD_UPGRADE_TEST_MARKER", marker)
			t.Setenv("DISCORD_UPGRADE_TEST_VERSION", "v1.2.0")
			staging := t.TempDir()
			calls := 0
			verifyErr := errors.New("wrong workflow identity")
			candidate, err := fetch(t.Context(), server.Client(), server.URL, "v1.1.0", staging, func(_ context.Context, path, tag string) error {
				calls++
				if _, err := os.Stat(marker); !os.IsNotExist(err) {
					t.Fatalf("candidate was executed before provenance verification: %v", err)
				}
				data, err := os.ReadFile(path)
				if err != nil || sha256.Sum256(data) != digest || tag != "v1.2.0" {
					t.Fatalf("wrong bytes or tag sent to verifier: %s, %v", tag, err)
				}
				if reject {
					return verifyErr
				}
				return nil
			})
			if calls != 1 {
				t.Fatalf("expected one provenance check, got %d", calls)
			}
			if reject {
				if files, _ := os.ReadDir(staging); !errors.Is(err, verifyErr) || candidate != "" || len(files) != 0 {
					t.Fatalf("invalid candidate survived: %q, %v, %v", candidate, err, files)
				}
				if _, err := os.Stat(marker); !os.IsNotExist(err) {
					t.Fatalf("rejected binary ran: %v", err)
				}
			} else if _, runErr := os.ReadFile(marker); err != nil || candidate == "" || runErr != nil {
				t.Fatalf("candidate was not staged after verification: %q, %v, %v", candidate, err, runErr)
			}
		})
	}
}
func TestPinnedDownload(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x  %s\n", sha256.Sum256(body), binaryName())
	for _, tc := range []struct {
		name, version string
		ok            bool
	}{
		{"success", "v1.2.0", true}, {"mismatched tag", "v1.3.0", false}, {"truncated", "v1.2.0", false}, {"checksum", "v1.2.0", false}, {"duplicate", "v1.2.0", false}, {"downgrade", "v1.2.0", false}, {"preview", "v1.2.0", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DISCORD_UPGRADE_TEST_VERSION", tc.version)
			dir := t.TempDir()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/releases/latest":
					tag := "v1.2.0"
					if tc.name == "preview" {
						tag += "-rc.1"
					}
					http.Redirect(w, r, "/releases/tag/"+tag, http.StatusFound)
				case "/releases/tag/v1.2.0", "/releases/tag/v1.2.0-rc.1":
				case "/releases/download/v1.2.0/SHA256SUMS":
					if tc.name == "checksum" {
						fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(nil), binaryName())
						return
					}
					fmt.Fprint(w, digest)
					if tc.name == "duplicate" {
						fmt.Fprint(w, digest)
					}
				case "/releases/download/v1.2.0/" + binaryName():
					if tc.name == "truncated" {
						w.Header().Set("Content-Length", fmt.Sprint(len(body)))
						w.Write(body[:5])
						return
					}
					w.Write(body)
				default:
					t.Errorf("unexpected URL %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			current := "v1.1.0"
			if tc.name == "downgrade" {
				current = "v1.10.0"
			}
			got, err := Fetch(t.Context(), server.Client(), server.URL, current, dir)
			if (err == nil) != tc.ok {
				t.Fatalf("staged=%q err=%v", got, err)
			}
			if tc.ok {
				sums := filepath.Join(dir, "SHA256SUMS")
				if err := os.WriteFile(sums, []byte(digest), 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := Verify(t.Context(), got, sums, current, dir); err != nil {
					t.Fatal(err)
				}
			} else if files, _ := os.ReadDir(dir); len(files) > 0 {
				t.Fatal("left unverified artifacts")
			}
		})
	}
}
