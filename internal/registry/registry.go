// Package registry asks a container registry whether an image exists.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Credentials struct {
	Host     string
	Username string
	Password string
}

// ErrDenied: the registry refused the credentials.
var ErrDenied = errors.New("the registry refused the user name or the token")

// Split divides an image reference into its registry host ("" for Docker Hub),
// repository and tag or digest.
func Split(image string) (host, repository, reference string) {
	rest, digest, hasDigest := strings.Cut(image, "@")
	first, tail, ok := strings.Cut(rest, "/")
	if ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		host, rest = first, tail
	}
	reference = "latest"
	if i := strings.LastIndex(rest, ":"); i > strings.LastIndex(rest, "/") {
		rest, reference = rest[:i], rest[i+1:]
	}
	if hasDigest {
		reference = digest
	}
	return host, rest, reference
}

func scheme(host string) string {
	name, _, _ := strings.Cut(host, ":")
	if name == "localhost" || name == "127.0.0.1" {
		return "http"
	}
	return "https"
}

var param = regexp.MustCompile(`(\w+)="([^"]*)"`)

// Exists asks for the manifest of the image, which downloads nothing.
func Exists(ctx context.Context, client *http.Client, cred Credentials, image string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	host, repository, reference := Split(image)
	if host == "" || host != cred.Host {
		return false, fmt.Errorf("%s is not in %s", image, cred.Host)
	}
	manifest := fmt.Sprintf("%s://%s/v2/%s/manifests/%s", scheme(host), host, repository, reference)
	head := func(auth func(*http.Request)) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, manifest, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json")
		if auth != nil {
			auth(req)
		}
		res, err := client.Do(req)
		if err == nil {
			res.Body.Close()
		}
		return res, err
	}
	res, err := head(nil)
	if err != nil {
		return false, fmt.Errorf("the registry does not answer: %w", err)
	}
	if res.StatusCode == http.StatusUnauthorized {
		challenge := res.Header.Get("WWW-Authenticate")
		auth := func(r *http.Request) { r.SetBasicAuth(cred.Username, cred.Password) }
		if strings.HasPrefix(strings.ToLower(challenge), "bearer ") {
			token, err := bearerToken(ctx, client, cred, challenge, repository)
			if err != nil {
				return false, err
			}
			auth = func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
		}
		if res, err = head(auth); err != nil {
			return false, fmt.Errorf("the registry does not answer: %w", err)
		}
	}
	switch res.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return false, ErrDenied
	}
	return false, fmt.Errorf("the registry answered %d", res.StatusCode)
}

// bearerToken exchanges the credentials for a short-lived token at the address
// the registry named, as `docker login` does.
func bearerToken(ctx context.Context, client *http.Client, cred Credentials, challenge, repository string) (string, error) {
	p := map[string]string{}
	for _, m := range param.FindAllStringSubmatch(challenge, -1) {
		p[m[1]] = m[2]
	}
	realm, err := url.Parse(p["realm"])
	if err != nil || (realm.Scheme != "https" && realm.Scheme != scheme(realm.Host)) {
		return "", errors.New("the registry sent an unusable login address")
	}
	q := realm.Query()
	q.Set("service", p["service"])
	q.Set("scope", "repository:"+repository+":pull")
	realm.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, realm.String(), nil)
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(cred.Username, cred.Password)
	res, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("the registry's login does not answer: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", ErrDenied
	}
	var out struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out); err != nil {
		return "", err
	}
	if out.Token == "" {
		out.Token = out.AccessToken
	}
	return out.Token, nil
}
