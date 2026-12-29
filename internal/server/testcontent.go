package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"chiperka-hub/internal/compile"
	"chiperka-hub/internal/model"
	"chiperka-hub/internal/store"
)

var jsonPathType = regexp.MustCompile(`^response\.body\.jsonPath\[(\d+)\]$`)

// describeAssertions adds what the worker leaves out of its results: which
// content a snapshot was compared with and the path behind "jsonPath[0]".
func describeAssertions(as []AssertionView, definition json.RawMessage) {
	var test model.Test
	json.Unmarshal(definition, &test)
	var paths [][]string // per response assertion with JSON paths
	for _, a := range test.Assertions {
		if a.Response == nil || a.Response.Body == nil || len(a.Response.Body.JsonPath) == 0 {
			continue
		}
		var p []string
		for _, jp := range a.Response.Body.JsonPath {
			p = append(p, jp.Path)
		}
		paths = append(paths, p)
	}

	group := -1 // the numbering starts again with every response assertion
	for i := range as {
		a := &as[i]
		if m := jsonPathType.FindStringSubmatch(a.Type); m != nil {
			n, _ := strconv.Atoi(m[1])
			if n == 0 {
				group++
			}
			if group >= 0 && group < len(paths) && n < len(paths[group]) {
				a.JSONPath = paths[group][n]
			}
			continue
		}
		what, ok := strings.CutSuffix(a.Type, ".snapshot")
		if !ok {
			continue
		}
		a.Snapshot = a.Expected
		switch {
		case what == "response.body":
			a.SnapshotOf = "response"
		case what == "cli.stdout" || what == "cli.stderr":
			a.SnapshotOf = strings.TrimPrefix(what, "cli.")
		case strings.HasPrefix(what, "artifact."):
			a.SnapshotOf, a.Artifact = "artifact", strings.TrimPrefix(what, "artifact.")
		}
	}
}

// testFiles lists the snapshots the test compares with and whether the CLI uploaded them.
func (s *Server) testFiles(ctx context.Context, t *store.Test) []TestFile {
	files := []TestFile{}
	var test model.Test
	json.Unmarshal(t.Definition, &test)
	paths := compile.SnapshotPaths(test)
	if len(paths) == 0 {
		return files
	}
	uploaded := map[string]int64{}
	snapshots, _ := s.store.ListRunSnapshots(ctx, t.RunID)
	for _, sn := range snapshots {
		uploaded[sn.Path] = sn.Size
	}
	for _, p := range paths {
		size, ok := uploaded[p]
		files = append(files, TestFile{Path: p, Size: size, Missing: !ok})
	}
	return files
}

// setResponseKind tells text responses from binary ones. Workers before 2.13
// sent a binary body only as text, with its bytes replaced by U+FFFD.
func setResponseKind(ex *HTTPExchangeView, data map[string]any) {
	ex.ResponseSize = int64(len(ex.ResponseBody))
	if n := num(data["body_size"]); n > 0 {
		ex.ResponseSize = n
	}
	if str(data["body_base64"]) != "" {
		ex.ResponseBinary = true
	} else if strings.ContainsRune(ex.ResponseBody, '\uFFFD') && !isTextType(headerValue(data["headers"], "Content-Type")) {
		ex.ResponseBinary, ex.ResponseDamaged = true, true
	}
}

func headerValue(headers any, name string) string {
	m, _ := headers.(map[string]any)
	for k, v := range m {
		if !strings.EqualFold(k, name) {
			continue
		}
		if list, ok := v.([]any); ok && len(list) > 0 {
			return str(list[0])
		}
		return str(v)
	}
	return ""
}

func isTextType(contentType string) bool {
	mt, _, _ := mime.ParseMediaType(contentType)
	return mt == "" || strings.HasPrefix(mt, "text/") || strings.HasSuffix(mt, "json") || strings.HasSuffix(mt, "xml") ||
		strings.HasSuffix(mt, "yaml") || strings.HasSuffix(mt, "javascript") || mt == "application/x-www-form-urlencoded"
}

// GET /api/tests/{id}/http/{step}/body returns a response body as the tested service sent it.
func (s *Server) handleTestHTTPBody(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.GetTest(r.Context(), pathInt(r, "id"))
	if err != nil {
		storeError(w, err)
		return
	}
	var results map[string]stepResult
	if t.JobID != 0 {
		job, err := s.store.GetJob(r.Context(), t.JobID)
		if err != nil {
			storeError(w, err)
			return
		}
		json.Unmarshal(job.StepResults, &results)
	}
	res, ok := results[r.PathValue("step")]
	if _, isHTTP := res.Data["status_code"]; !ok || !isHTTP {
		writeError(w, http.StatusNotFound, "no response of this step")
		return
	}
	body := []byte(str(res.Data["body"]))
	if enc := str(res.Data["body_base64"]); enc != "" {
		if body, err = base64.StdEncoding.DecodeString(enc); err != nil {
			writeError(w, http.StatusInternalServerError, "corrupt body")
			return
		}
	}
	contentType := headerValue(res.Data["headers"], "Content-Type")
	if contentType == "" {
		contentType = "text/plain; charset=utf-8"
	}
	name := "response" + extensionOf(contentType)
	protectContent(w, name)
	w.Header().Set("Content-Type", contentType)
	if r.URL.Query().Get("download") != "" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	}
	w.Write(body)
}

func extensionOf(contentType string) string {
	mt, _, _ := mime.ParseMediaType(contentType)
	switch mt { // types with several extensions, of which the first is unusual
	case "text/html":
		return ".html"
	case "text/plain":
		return ".txt"
	case "image/jpeg":
		return ".jpg"
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return ".xlsx"
	}
	if exts, _ := mime.ExtensionsByType(contentType); len(exts) > 0 {
		return exts[0]
	}
	return ""
}

// protectContent keeps files made by tests from acting as pages of the hub: they
// must not run scripts with the session of whoever opens them. Browsers refuse
// to show a PDF in a sandbox; their viewer isolates it already.
func protectContent(w http.ResponseWriter, name string) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !strings.EqualFold(filepath.Ext(name), ".pdf") {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:")
	}
}
