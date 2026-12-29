package cloud

import (
	"context"
	"strings"
	"testing"
	"time"

	"chiperka-hub/internal/store"
)

// run lets the build proceed: ticks, and the worker of the check server signs in.
func (e *env) runBuild(signIn bool) *store.CloudImage {
	e.t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, s := range e.active() {
			if signIn && s.Purpose == store.CloudPurposeCheck && s.WorkerID != "" {
				if w, err := e.st.GetWorker(ctx, s.WorkerID); err == nil && !w.Paused {
					e.t.Fatal("the worker of a check server may take tests")
				}
				e.a.update(ctx, s.ID, func(c *store.CloudServer) bool {
					if c.Status != store.CloudStarting {
						return false
					}
					c.Status, c.WorkerAt = store.CloudWorking, c.ProviderCreatedAt+30_000
					return true
				})
			}
		}
		e.a.tick(ctx, time.Now())
		if !e.a.building("") {
			e.wait()
			imgs, _ := e.st.ListCloudImages(ctx, 1)
			if len(imgs) == 0 {
				return nil
			}
			return &imgs[0]
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.t.Fatal("the build did not end")
	return nil
}

func imageEnv(t *testing.T, mutate func(*Settings)) *env {
	e := newProviderEnv(t, "aws", func(s *Settings) {
		s.Provider = "aws"
		if mutate != nil {
			mutate(s)
		}
	})
	e.a.buildPoll = 2 * time.Millisecond
	e.p.report = "ok w:1\nok app:1\n"
	e.a.SetImageSource(func(context.Context) ImageContents {
		return ImageContents{Images: []ImageItem{{"app:1", "demo"}, {"r.example/app:1", "demo"}}, Notes: []string{"demo: a note"},
			Logins: []ImageLogin{{"r.example", "u", "secret", []string{"r.example/app:1"}}}}
	})
	return e
}

func (e *env) buildImage(signIn bool) *store.CloudImage {
	e.t.Helper()
	if _, err := e.a.StartImageBuild(context.Background(), "test"); err != nil {
		e.t.Fatal(err)
	}
	return e.runBuild(signIn)
}

func TestImageIsUsedOnlyWhenSwitchedOn(t *testing.T) {
	e := imageEnv(t, nil)
	ctx := context.Background()
	img := e.buildImage(true)
	if img.Status != store.ImageReady || img.ImageID == "" || img.StartMs != 30_000 {
		t.Fatalf("build: %+v", img)
	}
	if strings.Contains(img.Log+string(img.Contents), "secret") {
		t.Fatal("the record holds the registry password")
	}
	if e.p.count() != 0 || len(e.active()) != 0 {
		t.Fatalf("%d servers left at the provider, %d in the hub", e.p.count(), len(e.active()))
	}
	builder, check := e.p.created[0], e.p.created[1]
	if !builder.StopOnShutdown || builder.Spot || builder.Image != "ubuntu-24.04" || check.Image != img.ImageID {
		t.Fatalf("builder %+v, check from %q", builder, check.Image)
	}
	if i, j := strings.Index(builder.UserData, "pull 'app:1'"), strings.Index(builder.UserData, "docker login"); i < 0 || j < i || strings.Index(builder.UserData, "pull 'r.example/app:1'") < j {
		t.Fatal("private images must be pulled after the login, public ones before it")
	}
	if e.a.SpendBetween(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Second)) < 0 {
		t.Fatal("spend")
	}

	launched := func() CreateRequest {
		if _, err := e.a.Launch(ctx, 1); err != nil {
			t.Fatal(err)
		}
		e.wait()
		return e.p.created[len(e.p.created)-1]
	}
	if r := launched(); r.Image != "" {
		t.Fatalf("switched off, but a server started from %q", r.Image)
	}
	st := e.a.Settings()
	st.ImageUse = true
	e.a.SaveSettings(ctx, st, "test", "")
	if r := launched(); r.Image != img.ImageID {
		t.Fatalf("switched on, but a server started from %q", r.Image)
	}

	// An image that is gone at the provider must not stop servers.
	e.p.badImage = img.ImageID
	if r := launched(); r.Image != "" {
		t.Fatalf("no fallback: %q", r.Image)
	}
	for _, s := range e.active() {
		if s.Purpose != "" {
			t.Fatalf("unexpected %+v", s)
		}
	}
}

func TestFailedCheckKeepsThePreviousImage(t *testing.T) {
	e := imageEnv(t, func(s *Settings) { s.ImageUse = true })
	ctx := context.Background()
	good := e.buildImage(true)

	e.p.report = "ok w:1\nfailed app:1\n"
	bad := e.buildImage(true)
	if bad.Status != store.ImageFailed || !strings.Contains(bad.Error, "app:1") {
		t.Fatalf("%+v", bad)
	}
	if id, own := e.a.serverImage(ctx, e.a.Settings(), "aws"); id != good.ImageID || !own {
		t.Fatalf("servers start from %q", id)
	}
	left, _ := e.p.ListImages(ctx, e.a.hubImageKind())
	if len(left) != 1 || left[0].ID != good.ImageID {
		t.Fatalf("images left: %+v", left)
	}
	if old, _ := e.p.ListImages(ctx, ImageKind); len(old) != 0 {
		t.Fatal("a hub image must not look like one of build-image")
	}

	// Two are kept; deleting the newest goes back to the one before.
	e.p.report = "ok w:1\n"
	second, third := e.buildImage(true), e.buildImage(true)
	left, _ = e.p.ListImages(ctx, e.a.hubImageKind())
	if len(left) != 2 {
		t.Fatalf("images left: %+v", left)
	}
	if err := e.a.DeleteImage(ctx, third.ID); err != nil {
		t.Fatal(err)
	}
	if id, _ := e.a.serverImage(ctx, e.a.Settings(), "aws"); id != second.ImageID {
		t.Fatalf("servers start from %q", id)
	}
}

func TestCancelledBuildLeavesNoServers(t *testing.T) {
	e := imageEnv(t, nil)
	img, err := e.a.StartImageBuild(context.Background(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.StartImageBuild(context.Background(), "test"); err != ErrBuildRunning {
		t.Fatalf("two builds at once: %v", err)
	}
	started := func() int { e.p.mu.Lock(); defer e.p.mu.Unlock(); return len(e.p.created) }
	for started() < 2 { // the check server runs, its worker never signs in
		e.a.tick(context.Background(), time.Now())
		time.Sleep(2 * time.Millisecond)
	}
	if err := e.a.CancelImageBuild(img.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.runBuild(false); got.Status != store.ImageCancelled {
		t.Fatalf("%+v", got)
	}
	e.tick(time.Now())
	if e.p.count() != 0 || len(e.active()) != 0 {
		t.Fatalf("%d servers left, %d active", e.p.count(), len(e.active()))
	}
}

func TestRestartCleansUpTheBuild(t *testing.T) {
	e := imageEnv(t, nil)
	ctx := context.Background()
	inst, _ := e.p.Create(ctx, CreateRequest{Name: "ci-old"})
	e.st.InsertCloudServer(ctx, &store.CloudServer{ID: "ci-old", Provider: "aws", ProviderID: inst.ID, Status: store.CloudStarting,
		Purpose: store.CloudPurposeBuild, CreatedAt: store.Now(), ProviderCreatedAt: store.Now()})
	e.st.CreateCloudImage(ctx, &store.CloudImage{Provider: "aws", Status: store.ImageBuilding})
	e.a.resume(ctx)
	e.tick(time.Now())
	if e.p.count() != 0 {
		t.Fatal("the build server survived the restart")
	}
	if imgs, _ := e.st.ListCloudImages(ctx, 5); imgs[0].Status != store.ImageFailed {
		t.Fatalf("%+v", imgs[0])
	}
}

func TestNightlyBuild(t *testing.T) {
	e := imageEnv(t, func(s *Settings) { s.ImageAuto = true })
	ctx := context.Background()
	at := func(day, hour int) time.Time { return time.Date(2030, 1, day, hour, 5, 0, 0, time.Local) }
	tick := func(now time.Time) bool {
		e.a.lastPrune = now
		e.a.imageTick(ctx, now)
		return e.a.building("")
	}
	if tick(at(1, 1)) || tick(at(1, 9)) {
		t.Fatal("built outside the night")
	}
	e.queue = 5
	if tick(at(1, 2)) {
		t.Fatal("built while tests wait")
	}
	e.queue = 0
	if !tick(at(1, 3)) {
		t.Fatal("no build in a quiet night")
	}
	if img := e.runBuild(true); img.Status != store.ImageReady || img.Trigger != "nightly" {
		t.Fatalf("%+v", img)
	}
	if tick(at(1, 4)) {
		t.Fatal("built twice in one night")
	}
	n := len(e.p.created)
	tick(at(2, 2))
	e.runBuild(true)
	if imgs, _ := e.st.ListCloudImages(ctx, 9); len(e.p.created) != n || len(imgs) != 1 {
		t.Fatal("built again although nothing changed")
	}
	if d, ok := nightOf("23:30", at(2, 1)); !ok || d != "2030-01-01" {
		t.Fatalf("a night over midnight: %s %v", d, ok)
	}
}
