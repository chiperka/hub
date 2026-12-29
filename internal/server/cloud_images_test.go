package server

import (
	"context"
	"strings"
	"testing"
)

// The server image gets the images of the latest commit CI built them for, with
// the login they need; the login never leaves the hub through the API.
func TestImagesForTheServerImage(t *testing.T) {
	h := newHarness(t)
	forge, _ := fakeForge(t)
	h.connect(forge)
	h.do("POST", "/api/projects", "", map[string]string{"slug": "unused"}, nil)

	c := h.s.testImages(context.Background())
	if len(c.Logins) != 1 || c.Logins[0].Password != "tok" || len(c.Logins[0].Images) == 0 {
		t.Fatalf("logins: %+v, notes: %v", c.Logins, c.Notes)
	}
	for _, i := range c.Logins[0].Images {
		if !strings.Contains(i, commitOld) {
			t.Errorf("%s: only the older commit has images", i)
		}
	}
	for _, i := range c.Images {
		if i.From != "demo" {
			t.Errorf("%+v", i)
		}
	}
}
