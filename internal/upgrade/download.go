// Package upgrade downloads and validates stable bot releases.
package upgrade

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

const (
	maxSumsSize        = 1 << 20
	maxBinarySize      = 256 << 20
	officialRepository = "BuKeMod/discord-bot-go"
	OfficialReleaseURL = "https://github.com/" + officialRepository
)

var stableTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// Fetch downloads the latest stable native binary and stages it in dir after
// checking its pinned checksum, embedded version, and runtime platform.
func Fetch(ctx context.Context, client *http.Client, baseURL, currentVersion, dir string) (string, error) {
	return fetch(ctx, client, baseURL, currentVersion, dir, nil)
}

// FetchWithProvenance verifies the official workflow and the live tag commit
// with GitHub CLI before executing the downloaded binary for any reason.
func FetchWithProvenance(ctx context.Context, client *http.Client, currentVersion, dir string) (string, error) {
	gh, err := exec.LookPath("gh")
	if err != nil {
		return "", errors.New("upgrade: GitHub CLI is required to verify release provenance")
	}
	return fetch(ctx, client, OfficialReleaseURL, currentVersion, dir, func(ctx context.Context, path, tag string) error {
		return verifyReleaseProvenance(ctx, gh, path, tag)
	})
}

type provenanceVerifier func(ctx context.Context, path, tag string) error

func fetch(ctx context.Context, client *http.Client, baseURL, currentVersion, dir string, verify provenanceVerifier) (string, error) {
	base, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || base.Host == "" || (base.Scheme != "https" && !isLoopbackURL(base)) {
		return "", errors.New("upgrade: invalid release base URL")
	}
	if client == nil {
		client = http.DefaultClient
	}
	// Release assets redirect to a CDN. Keep the original transport security.
	safe := *client
	safe.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != base.Scheme || len(via) >= 10 {
			return errors.New("upgrade: unsafe redirect")
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(req, via)
		}
		return nil
	}
	return fetchPinned(ctx, &safe, base, currentVersion, dir, verify)
}

func fetchPinned(ctx context.Context, client *http.Client, base *url.URL, currentVersion, dir string, verify provenanceVerifier) (string, error) {
	latestURL := *base
	latestURL.Path = strings.TrimRight(base.Path, "/") + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("upgrade: find latest release: %w", err)
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("upgrade: latest release returned HTTP %d", resp.StatusCode)
	}
	finalURL := resp.Request.URL
	if finalURL == nil || finalURL.Host != base.Host || !strings.HasPrefix(finalURL.Path, strings.TrimRight(base.Path, "/")+"/releases/tag/") {
		return "", errors.New("upgrade: latest release did not redirect to a release tag")
	}
	tag := strings.TrimPrefix(finalURL.Path, strings.TrimRight(base.Path, "/")+"/releases/tag/")
	if !stableTag.MatchString(tag) {
		return "", fmt.Errorf("upgrade: invalid stable release tag %q", tag)
	}
	if tag == currentVersion {
		return "", errors.New("already running this version")
	}
	if older(tag, currentVersion) {
		return "", fmt.Errorf("upgrade: refusing downgrade from %s to %s", currentVersion, tag)
	}
	filename := binaryName()
	sumsURL := *base
	sumsURL.Path = strings.TrimRight(base.Path, "/") + "/releases/download/" + tag + "/SHA256SUMS"
	sums, err := getBounded(ctx, client, sumsURL.String(), maxSumsSize)
	if err != nil {
		return "", fmt.Errorf("upgrade: download checksums: %w", err)
	}
	digest, err := checksumFor(sums, filename)
	if err != nil {
		return "", err
	}
	binURL := *base
	binURL.Path = strings.TrimRight(base.Path, "/") + "/releases/download/" + tag + "/" + filename
	body, err := getBounded(ctx, client, binURL.String(), maxBinarySize)
	if err != nil {
		return "", fmt.Errorf("upgrade: download binary: %w", err)
	}
	if got := sha256.Sum256(body); !strings.EqualFold(hex.EncodeToString(got[:]), digest) {
		return "", errors.New("upgrade: binary checksum mismatch")
	}
	return stageVerified(ctx, body, tag, currentVersion, dir, verify)
}

// Verify validates an already-downloaded binary against a SHA256SUMS file and
// stages a verified, executable copy in dir.
func Verify(ctx context.Context, binary, sums, currentVersion, dir string) (string, error) {
	data, err := readBoundedFile(binary, maxBinarySize)
	if err != nil {
		return "", err
	}
	sumData, err := readBoundedFile(sums, maxSumsSize)
	if err != nil {
		return "", err
	}
	digest, err := checksumFor(sumData, binaryName())
	if err != nil {
		return "", err
	}
	got := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(got[:]), digest) {
		return "", errors.New("upgrade: binary checksum mismatch")
	}
	return stageVerified(ctx, data, "", currentVersion, dir, nil)
}

func stageVerified(ctx context.Context, data []byte, version, currentVersion, dir string, verify provenanceVerifier) (string, error) {
	if version != "" && !stableTag.MatchString(version) {
		return "", fmt.Errorf("upgrade: invalid release version %q", version)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, tempBinaryPattern())
	if err != nil {
		return "", err
	}
	path := tmp.Name()
	keep := false
	defer func() {
		tmp.Close()
		if !keep {
			os.Remove(path)
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return "", err
	}
	if err = tmp.Sync(); err != nil {
		return "", err
	}
	if err = tmp.Close(); err != nil {
		return "", err
	}
	if verify != nil {
		if err := verify(ctx, path, version); err != nil {
			return "", fmt.Errorf("upgrade: verify release provenance: %w", err)
		}
	}
	if err = os.Chmod(path, 0755); err != nil {
		return "", err
	}
	actualVersion, err := binaryVersion(ctx, path)
	if err != nil {
		return "", err
	}
	if !stableTag.MatchString(actualVersion) || older(actualVersion, currentVersion) {
		return "", errors.New("upgrade: not a stable upgrade")
	}
	if actualVersion == currentVersion {
		return "", errors.New("already running this version")
	}
	if version != "" && actualVersion != version {
		return "", fmt.Errorf("upgrade: binary version %s does not match release %s", actualVersion, version)
	}
	keep = true
	return path, nil
}

var releaseCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

func verifyReleaseProvenance(ctx context.Context, gh, path, tag string) error {
	if !stableTag.MatchString(tag) {
		return errors.New("invalid release tag")
	}
	ref := "refs/tags/" + tag
	output, err := exec.CommandContext(ctx, gh, "api", "--hostname", "github.com", "repos/"+officialRepository+"/commits/"+ref, "--jq", ".sha").Output()
	if err != nil {
		return fmt.Errorf("resolve release tag: %w", err)
	}
	commit := strings.TrimSpace(string(output))
	if !releaseCommit.MatchString(commit) {
		return errors.New("invalid release commit returned by GitHub")
	}
	return exec.CommandContext(ctx, gh, "attestation", "verify", path,
		"--hostname", "github.com", "--repo", officialRepository,
		"--signer-workflow", officialRepository+"/.github/workflows/ci.yml",
		"--source-ref", ref, "--source-digest", commit, "--deny-self-hosted-runners").Run()
}

func binaryVersion(ctx context.Context, path string) (string, error) {
	cmd := exec.CommandContext(ctx, path, "-version")
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("upgrade: run binary -version: %w", err)
	}
	line := strings.TrimSpace(string(output))
	var version, platform string
	if _, err := fmt.Sscanf(line, "discord-bot %s (%s", &version, &platform); err != nil {
		return "", errors.New("upgrade: unexpected binary -version output")
	}
	if platform != runtime.GOOS+"/"+runtime.GOARCH+"," {
		return "", fmt.Errorf("upgrade: binary platform %q does not match %s/%s", strings.TrimSuffix(platform, ","), runtime.GOOS, runtime.GOARCH)
	}
	return version, nil
}

func checksumFor(data []byte, filename string) (string, error) {
	var found string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 || len(fields[0]) != sha256.Size*2 {
			return "", errors.New("upgrade: malformed SHA256SUMS entry")
		}
		if _, err := hex.DecodeString(fields[0]); err != nil {
			return "", errors.New("upgrade: malformed SHA256SUMS digest")
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == filename {
			if found != "" {
				return "", errors.New("upgrade: duplicate checksum entry")
			}
			found = strings.ToLower(fields[0])
		}
	}
	if found == "" {
		return "", fmt.Errorf("upgrade: no checksum for %s", filename)
	}
	return found, nil
}

func getBounded(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("response exceeds size limit")
	}
	return data, nil
}

func readBoundedFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("upgrade: file exceeds size limit")
	}
	return data, nil
}

func binaryName() string {
	name := "discord-bot-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

func tempBinaryPattern() string { return ".discord-bot-*" + executableSuffix() }

func executableSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func older(candidate, current string) bool {
	if !stableTag.MatchString(candidate) || !stableTag.MatchString(current) {
		return false
	}
	var a, b [3]uint64
	for i, part := range strings.Split(candidate[1:], ".") {
		a[i], _ = strconv.ParseUint(part, 10, 64)
	}
	for i, part := range strings.Split(current[1:], ".") {
		b[i], _ = strconv.ParseUint(part, 10, 64)
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

func isLoopbackURL(u *url.URL) bool {
	if u.Scheme != "http" {
		return false
	}
	host, _, err := net.SplitHostPort(u.Host)
	if err != nil {
		host = u.Hostname()
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() || strings.EqualFold(host, "localhost")
}
