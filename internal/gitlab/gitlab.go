// Package gitlab reads a repository through the GitLab API. It only ever sends
// GET requests, so a token with the read_api and read_repository scopes is enough.
package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client reads one GitLab project.
type Client struct {
	Host    string // https://gitlab.com
	Project string // group/subgroup/project
	Token   string
	HTTP    *http.Client
}

// Error is an answer other than 200.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// IsNotFound: the project, branch or file does not exist, or the token cannot see it.
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// ParseURL splits the web address of a project into its host and path.
func ParseURL(raw string) (host, project string, err error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return "", "", errors.New("the repository must be a web address such as https://gitlab.com/group/project")
	}
	project, _, _ = strings.Cut(strings.Trim(u.Path, "/"), "/-/")
	project = strings.TrimSuffix(project, ".git")
	if !strings.Contains(project, "/") {
		return "", "", errors.New("the repository address must contain the group and the project")
	}
	return u.Scheme + "://" + u.Host, project, nil
}

func (c *Client) get(ctx context.Context, path string, query url.Values) (*http.Response, error) {
	u := c.Host + "/api/v4/projects/" + url.PathEscape(c.Project) + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	// Go drops Authorization when a redirect leads to another host, unlike PRIVATE-TOKEN.
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitLab does not answer: %w", err)
	}
	if res.StatusCode == http.StatusOK {
		return res, nil
	}
	io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	msg := fmt.Sprintf("GitLab answered %d", res.StatusCode)
	switch res.StatusCode {
	case http.StatusUnauthorized:
		msg = "GitLab rejected the token: it is wrong or has expired"
	case http.StatusForbidden:
		msg = "the token may not do this; it needs the read_api and read_repository scopes"
	case http.StatusNotFound:
		msg = "GitLab found nothing; check the address, or whether the token can see the project"
	case http.StatusTooManyRequests:
		msg = "GitLab limits the number of requests; try again in a minute"
	}
	return nil, &Error{Status: res.StatusCode, Message: msg}
}

func (c *Client) json(ctx context.Context, path string, query url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := c.get(ctx, path, query)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out)
}

type Project struct {
	DefaultBranch string `json:"default_branch"`
	WebURL        string `json:"web_url"`
}

func (c *Client) GetProject(ctx context.Context) (*Project, error) {
	var p Project
	return &p, c.json(ctx, "", nil, &p)
}

type Commit struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	AuthorName string `json:"author_name"`
	Date       string `json:"committed_date"`
}

type Branch struct {
	Name    string `json:"name"`
	Default bool   `json:"default"`
	Commit  Commit `json:"commit"`
}

// Branches lists the branches whose name contains search, the recently updated first.
func (c *Client) Branches(ctx context.Context, search string) ([]Branch, error) {
	q := url.Values{"per_page": {"100"}, "sort": {"updated_desc"}}
	if search != "" {
		q.Set("search", search)
	}
	out := []Branch{}
	return out, c.json(ctx, "/repository/branches", q, &out)
}

// GetCommit resolves a branch, tag or commit.
func (c *Client) GetCommit(ctx context.Context, ref string) (*Commit, error) {
	var out Commit
	return &out, c.json(ctx, "/repository/commits/"+url.PathEscape(ref), nil, &out)
}

// Commits lists the latest commits of a branch.
func (c *Client) Commits(ctx context.Context, ref string, limit int) ([]Commit, error) {
	out := []Commit{}
	return out, c.json(ctx, "/repository/commits", url.Values{"ref_name": {ref}, "per_page": {fmt.Sprint(limit)}}, &out)
}

// MergeRequest returns the number of the open merge request of a branch, or "".
func (c *Client) MergeRequest(ctx context.Context, branch string) (string, error) {
	var out []struct {
		IID int `json:"iid"`
	}
	err := c.json(ctx, "/merge_requests", url.Values{"source_branch": {branch}, "state": {"opened"}, "per_page": {"1"}}, &out)
	if err != nil || len(out) == 0 {
		return "", err
	}
	return fmt.Sprint(out[0].IID), nil
}

// Archive opens a tar.gz of one directory at a commit; an empty dir means everything.
func (c *Client) Archive(ctx context.Context, commit, dir string) (io.ReadCloser, error) {
	q := url.Values{"sha": {commit}}
	if dir != "" {
		q.Set("path", dir)
	}
	res, err := c.get(ctx, "/repository/archive.tar.gz", q)
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}
