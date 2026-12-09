// Package update checks an opt-in, signed release channel.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

const (
	releaseBase = "https://github.com/zhujiayi2/Encryption-Assistant/releases/"
	maxManifest = 64 << 10
	maxArtifact = 128 << 20
)

type Manifest struct {
	Version   string              `json:"version"`
	Expires   time.Time           `json:"expires"`
	Artifacts map[string]Artifact `json:"artifacts"`
}

type Artifact struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type Offer struct {
	Version  string
	Artifact Artifact
}

var ErrCurrent = errors.New("no newer signed update is available")

func Check(ctx context.Context, key ed25519.PublicKey, current, target string) (Offer, error) {
	source := releaseBase + "latest/download/"
	manifest, err := read(ctx, source+"update-manifest.json", maxManifest)
	if err != nil {
		return Offer{}, err
	}
	sig, err := read(ctx, source+"update-manifest.sig", ed25519.SignatureSize)
	if err != nil {
		return Offer{}, err
	}
	return verify(manifest, sig, key, current, target, time.Now())
}

func verify(manifest, sig []byte, key ed25519.PublicKey, current, target string, now time.Time) (Offer, error) {
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, manifest, sig) {
		return Offer{}, errors.New("update signature verification failed")
	}
	var data Manifest
	if err := json.Unmarshal(manifest, &data); err != nil {
		return Offer{}, err
	}
	if !data.Expires.After(now) {
		return Offer{}, errors.New("update manifest has expired")
	}
	running, err := parseVersion(current)
	if err != nil {
		return Offer{}, err
	}
	offered, err := parseVersion(data.Version)
	if err != nil {
		return Offer{}, err
	}
	newer := false
	for i := range offered {
		if offered[i] != running[i] {
			newer = offered[i] > running[i]
			break
		}
	}
	if !newer {
		return Offer{}, ErrCurrent
	}
	artifact, ok := data.Artifacts[target]
	expected := fmt.Sprintf("encryption-assistant-%s-%s.zip", data.Version, target)
	if !ok || artifact.Name != expected || path.Base(artifact.Name) != artifact.Name || artifact.Size <= 0 || artifact.Size > maxArtifact {
		return Offer{}, errors.New("invalid or missing update artifact")
	}
	if sum, err := hex.DecodeString(artifact.SHA256); err != nil || len(sum) != sha256.Size {
		return Offer{}, errors.New("invalid update checksum")
	}
	return Offer{data.Version, artifact}, nil
}

func parseVersion(version string) ([3]uint64, error) {
	var parsed [3]uint64
	components := strings.Split(version, ".")
	if len(components) != len(parsed) || len(version) > 30 {
		return parsed, errors.New("invalid update release version")
	}
	for i, part := range components {
		n, err := strconv.ParseUint(part, 10, 32)
		if err != nil || strconv.FormatUint(n, 10) != part {
			return parsed, errors.New("invalid update release version")
		}
		parsed[i] = n
	}
	return parsed, nil
}

func Download(ctx context.Context, dst io.Writer, offer Offer) error {
	url := releaseBase + "download/v" + offer.Version + "/" + offer.Artifact.Name
	response, err := request(ctx, url)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	return copyVerified(dst, response.Body, offer.Artifact)
}

func copyVerified(dst io.Writer, src io.Reader, artifact Artifact) error {
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, digest), io.LimitReader(src, artifact.Size+1))
	if err != nil {
		return err
	}
	expected, err := hex.DecodeString(artifact.SHA256)
	if err != nil || n != artifact.Size || subtle.ConstantTimeCompare(digest.Sum(nil), expected) != 1 {
		return errors.New("update download failed checksum or size verification")
	}
	return nil
}

func read(ctx context.Context, url string, limit int64) ([]byte, error) {
	response, err := request(ctx, url)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, errors.New("update metadata exceeds its size limit")
	}
	return body, nil
}

var client = &http.Client{
	Timeout: 4 * time.Minute,
	CheckRedirect: func(req *http.Request, prior []*http.Request) error {
		host := req.URL.Hostname()
		if len(prior) >= 6 || req.URL.Scheme != "https" || (host != "github.com" && host != "release-assets.githubusercontent.com" && host != "objects.githubusercontent.com") {
			return errors.New("update redirected to an untrusted destination")
		}
		return nil
	},
}

func request(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("update endpoint returned HTTP %d", response.StatusCode)
	}
	return response, nil
}
