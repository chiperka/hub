package cloud

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"chiperka-hub/internal/store"
)

// The hub can build the image its servers start from: a server pulls the worker
// and the test images, the provider makes an image of its disk, and a second
// server starts from it. Only an image that passed is used, and only with
// Settings.ImageUse. Two are kept, so the previous one is there to go back to.

const (
	imagesKept     = 2
	imageMaxAge    = 7 * 24 * time.Hour // rebuilt after that even without changes: tags such as mariadb:11 move
	imageTimeout   = 90 * time.Minute
	provisionLimit = 40 * time.Minute
	nightLength    = 5 * time.Hour // how long a nightly build waits for a quiet moment
	nightKey       = "cloud.image_night"
	// The worker runs it to call services.
	helperImage = "curlimages/curl:latest"
)

var (
	ErrBuildRunning = errors.New("an image is being built already")
	errCancelled    = errors.New("cancelled")
	errUnchanged    = errors.New("nothing changed")
)

// ImageItem is one container image in a server image.
type ImageItem struct {
	Image string `json:"image"`
	From  string `json:"from"` // "worker" or the project it belongs to
}

// ImageContents says what goes into a server image.
type ImageContents struct {
	Images []ImageItem `json:"images"`
	Notes  []string    `json:"notes"` // what is left out and why

	Logins []ImageLogin `json:"-"`
}

// digest changes when the list of images does.
func (c *ImageContents) digest() string {
	names := make([]string, 0, len(c.Images))
	for _, i := range c.Images {
		names = append(names, i.Image)
	}
	slices.Sort(names)
	sum := sha256.Sum256([]byte(strings.Join(names, "\n")))
	return hex.EncodeToString(sum[:8])
}

// ImageSource finds the test images of the projects.
type ImageSource func(ctx context.Context) ImageContents

func (a *Autoscaler) SetImageSource(src ImageSource) { a.imageSource = src }

// hubImageKind keeps two hubs in one account from using or deleting each other's images.
func (a *Autoscaler) hubImageKind() string { return "hub-" + a.hubID }

func (a *Autoscaler) workerImage(st Settings) string {
	return cmp.Or(st.WorkerImage, a.cfg.WorkerImage)
}

// serverImage is what new servers start from; own = an image the hub built.
// "" leaves the choice to the provider: the newest image from
// `chiperka-hub cloud build-image`, else stock Ubuntu.
func (a *Autoscaler) serverImage(ctx context.Context, st Settings, provider string) (image string, own bool) {
	if st.ServerImage != "" {
		return st.ServerImage, false
	}
	if st.ImageUse {
		if ready, err := a.store.ReadyCloudImages(ctx, provider); err == nil && len(ready) > 0 {
			return ready[0].ImageID, true
		}
	}
	return "", false
}

// ImageContents is what an image built now would hold.
func (a *Autoscaler) ImageContents(ctx context.Context) ImageContents {
	c := ImageContents{Notes: []string{}}
	seen := map[string]bool{}
	add := func(i ImageItem) {
		if i.Image != "" && !seen[i.Image] {
			seen[i.Image] = true
			c.Images = append(c.Images, i)
		}
	}
	add(ImageItem{a.workerImage(a.Settings()), "worker"})
	add(ImageItem{helperImage, "worker"})
	if a.imageSource != nil {
		tests := a.imageSource(ctx)
		for _, i := range tests.Images {
			add(i)
		}
		c.Notes, c.Logins = append(c.Notes, tests.Notes...), tests.Logins
	}
	return c
}

// ── state for the UI ────────────────────────────────────────────────────────

type ImageState struct {
	Provider string `json:"provider"`
	Use      bool   `json:"use"`
	Auto     bool   `json:"auto"`
	BuildAt  string `json:"build_at"`
	Building bool   `json:"building"`
	// Current is the ID of the build servers start from, 0 = none of the hub's.
	Current int64 `json:"current"`
	// StartsFrom names what new servers start from: hub, fixed (set in the
	// settings), prepared (made by build-image) or stock (plain Ubuntu).
	StartsFrom string             `json:"starts_from"`
	Image      string             `json:"image"`
	ImageError string             `json:"image_error,omitempty"` // the provider did not answer
	Builds     []store.CloudImage `json:"builds"`
}

func (a *Autoscaler) ImageState(ctx context.Context) (ImageState, error) {
	st := a.Settings()
	s := ImageState{Provider: st.Provider, Use: st.ImageUse, Auto: st.ImageAuto, BuildAt: st.ImageBuildAt, Building: a.building("")}
	var err error
	if s.Builds, err = a.store.ListCloudImages(ctx, 30); err != nil {
		return s, err
	}
	for i := range s.Builds {
		s.Builds[i].Log = ""
	}
	image, own := a.serverImage(ctx, st, st.Provider)
	s.Image = image
	switch {
	case own:
		s.StartsFrom = "hub"
		if ready, err := a.store.ReadyCloudImages(ctx, st.Provider); err == nil && len(ready) > 0 {
			s.Current = ready[0].ID
		}
	case image != "":
		s.StartsFrom = "fixed"
	default:
		s.StartsFrom = "stock"
		if p := a.provider(st.Provider); p != nil {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			img, err := p.LatestImage(ctx)
			if err != nil {
				s.ImageError = err.Error()
			} else if img != nil {
				s.StartsFrom, s.Image = "prepared", img.ID
			}
		}
	}
	return s, nil
}

// ── building ────────────────────────────────────────────────────────────────

type imageBuild struct {
	id      int64
	cancel  context.CancelCauseFunc
	servers map[string]bool // cloud servers it uses
	done    chan struct{}
}

// building reports whether the running build uses the server; "" = whether one runs.
func (a *Autoscaler) building(server string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.build != nil && (server == "" || a.build.servers[server])
}

// StartImageBuild builds an image in the background.
func (a *Autoscaler) StartImageBuild(ctx context.Context, trigger string) (*store.CloudImage, error) {
	return a.startBuild(ctx, trigger, false)
}

func (a *Autoscaler) startBuild(ctx context.Context, trigger string, onlyChanged bool) (*store.CloudImage, error) {
	st := a.Settings()
	p := a.provider(st.Provider)
	if p == nil {
		return nil, fmt.Errorf("%s is not configured on this hub", st.Provider)
	}
	bctx, cancelTimeout := context.WithTimeout(a.bg(), imageTimeout)
	bctx, cancel := context.WithCancelCause(bctx)
	b := &imageBuild{cancel: cancel, servers: map[string]bool{}, done: make(chan struct{})}
	a.mu.Lock()
	if a.build != nil {
		a.mu.Unlock()
		cancel(nil)
		cancelTimeout()
		return nil, ErrBuildRunning
	}
	a.build = b
	a.mu.Unlock()
	end := func() {
		cancel(nil)
		cancelTimeout()
		a.mu.Lock()
		a.build = nil
		a.mu.Unlock()
		close(b.done)
		a.notify("cloud")
	}
	img := &store.CloudImage{Provider: st.Provider, Status: store.ImageCollecting, Trigger: trigger}
	if err := a.store.CreateCloudImage(ctx, img); err != nil {
		end()
		return nil, err
	}
	a.mu.Lock()
	b.id = img.ID
	a.mu.Unlock()
	started := *img
	a.notify("cloud")
	go func() {
		defer end()
		a.runBuild(bctx, st, p, b, img, onlyChanged)
	}()
	return &started, nil
}

// CancelImageBuild stops the running build; its servers are deleted.
func (a *Autoscaler) CancelImageBuild(id int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.build == nil || a.build.id != id {
		return errors.New("this build is not running")
	}
	a.build.cancel(errCancelled)
	return nil
}

// DeleteImage removes a finished image at the provider. Servers then start from
// the previous one, or without any.
func (a *Autoscaler) DeleteImage(ctx context.Context, id int64) error {
	img, err := a.store.GetCloudImage(ctx, id)
	if err != nil {
		return err
	}
	if img.Status != store.ImageReady {
		return errors.New("there is no image to delete")
	}
	p := a.provider(img.Provider)
	if p == nil {
		return fmt.Errorf("%s is not configured on this hub", img.Provider)
	}
	// Out of use first: a server must not start from an image that is going away.
	img.Status = store.ImageDeleted
	if err := a.store.SaveCloudImage(ctx, img); err != nil {
		return err
	}
	a.event(ctx, "", "decision", "server image "+img.Name+" deleted", nil)
	if err := p.DeleteImage(ctx, img.ImageID); err != nil {
		return fmt.Errorf("the image is no longer used, but %s did not delete it (the hub tries again within an hour): %w", img.Provider, err)
	}
	return nil
}

func (a *Autoscaler) runBuild(ctx context.Context, st Settings, p Provider, b *imageBuild, img *store.CloudImage, onlyChanged bool) {
	keep := context.WithoutCancel(ctx) // for records and cleanup after a cancel
	logf := func(format string, args ...any) {
		img.Log += time.Now().Format("15:04:05") + " " + fmt.Sprintf(format, args...) + "\n"
		a.store.SaveCloudImage(keep, img)
		a.notify("cloud")
	}
	err := a.buildSteps(ctx, st, p, b, img, onlyChanged, logf)
	if cause := context.Cause(ctx); err != nil && cause != nil {
		if errors.Is(cause, context.DeadlineExceeded) {
			cause = fmt.Errorf("the build did not finish within %s", roundDur(imageTimeout))
		} else if !errors.Is(cause, errCancelled) {
			cause = errors.New("the hub is shutting down")
		}
		err = cause
	}
	a.mu.Lock()
	servers := make([]string, 0, len(b.servers))
	for id := range b.servers {
		servers = append(servers, id)
	}
	b.servers = map[string]bool{} // from now on every tick makes sure they go
	a.mu.Unlock()
	for _, id := range servers {
		a.goDestroy(id, store.CloudDeleted, "the image build ended")
	}
	if errors.Is(err, errUnchanged) {
		a.store.DeleteCloudImage(keep, img.ID)
		a.event(keep, "", "decision", "the server image is up to date, no build tonight", nil)
		return
	}
	img.FinishedAt = store.Now()
	switch {
	case err == nil:
		img.Status = store.ImageReady
		logf("ready")
		a.event(keep, "", "decision", fmt.Sprintf("server image %s is ready (%s)", img.Name, since(img.CreatedAt, img.FinishedAt)), nil)
	case errors.Is(err, errCancelled):
		img.Status = store.ImageCancelled
		logf("cancelled")
		a.event(keep, "", "decision", "the server image build was cancelled", nil)
	default:
		img.Status, img.Error = store.ImageFailed, err.Error()
		logf("failed: %v", err)
		a.event(keep, "", "error", "the server image build failed: "+err.Error(), nil)
	}
	pctx, cancel := context.WithTimeout(keep, 2*time.Minute)
	defer cancel()
	a.pruneImages(pctx, p)
}

func (a *Autoscaler) buildSteps(ctx context.Context, st Settings, p Provider, b *imageBuild, img *store.CloudImage, onlyChanged bool, logf func(string, ...any)) error {
	contents := a.ImageContents(ctx)
	img.Contents, _ = json.Marshal(contents)
	img.Digest = contents.digest()
	if err := ctx.Err(); err != nil {
		return err
	}
	if onlyChanged {
		ready, err := a.store.ReadyCloudImages(ctx, st.Provider)
		if err != nil {
			return err
		}
		if len(ready) > 0 && ready[0].Digest == img.Digest && time.Since(time.UnixMilli(ready[0].CreatedAt)) < imageMaxAge {
			return errUnchanged
		}
	}
	for _, i := range contents.Images {
		logf("goes in: %s (%s)", i.Image, i.From)
	}
	for _, n := range contents.Notes {
		logf("left out: %s", n)
	}
	est, err := a.roomForBuild(ctx, st)
	if err != nil {
		return err
	}
	if err := a.prepare(ctx, p, st); err != nil {
		return err
	}

	// 1. A server that pulls everything and powers off.
	private := map[string]bool{}
	for _, l := range contents.Logins {
		for _, i := range l.Images {
			private[i] = true
		}
	}
	names := []string{}
	for _, i := range contents.Images[1:] {
		if !private[i.Image] {
			names = append(names, i.Image)
		}
	}
	ud, err := ImageUserData{WorkerImage: contents.Images[0].Image, Images: names, Logins: contents.Logins}.Render()
	if err != nil {
		return err
	}
	base, err := p.BaseImage(ctx)
	if err != nil {
		return err
	}
	img.Status = store.ImageBuilding
	img.Name = "chiperka-hub-" + time.Now().UTC().Format("20060102-150405")
	builder, err := a.buildServer(ctx, st, b, store.CloudPurposeBuild, "builds a server image", base, est)
	if err != nil {
		return err
	}
	logf("starting server %s from stock Ubuntu", builder.ID)
	inst, err := a.place(ctx, st, p, CreateRequest{
		Name: builder.ID, Image: base, UserData: ud, DiskGB: min(DefaultImageDiskGB, st.DiskGB), Labels: managedLabels(a.hubID), StopOnShutdown: true,
	}, false) // on-demand: a spot server could be taken back half-way
	if err != nil {
		a.finishNow(context.WithoutCancel(ctx), builder.ID, store.CloudFailed, err.Error(), false)
		return fmt.Errorf("cannot start a server: %w", err)
	}
	price, priceErr := a.price(ctx, p, inst.Type, inst.Location, inst.Spot)
	a.update(context.WithoutCancel(ctx), builder.ID, func(c *store.CloudServer) bool {
		c.ProviderID, c.Type, c.Location, c.PublicIP, c.Status = inst.ID, inst.Type, inst.Location, inst.PublicIP, store.CloudStarting
		c.HourlyPrice, c.PriceUnknown, c.Currency, c.Image = price, priceErr != nil, p.Currency(), inst.Image
		c.ProviderCreatedAt = store.Now()
		if !inst.CreatedAt.IsZero() {
			c.ProviderCreatedAt = inst.CreatedAt.UnixMilli()
		}
		return true
	})
	logf("%s in %s installs Docker and pulls the images", inst.Type, inst.Location)
	from := time.Now()
	if err := a.waitStopped(ctx, p, builder.ID, inst.ID); err != nil {
		return err
	}

	// 2. An image of its disk.
	img.Status = store.ImageSaving
	logf("done in %s, saving the disk as %s", roundDur(time.Since(from)), img.Name)
	from = time.Now()
	made, err := p.CreateImage(ctx, inst.ID, img.Name, a.hubImageKind())
	if err != nil {
		return err
	}
	img.ImageID, img.SizeGB = made.ID, made.SizeGB
	logf("%s saved in %s", made.ID, roundDur(time.Since(from)))
	a.goDestroy(builder.ID, store.CloudDeleted, "the image is saved")

	// 3. A server from the new image; its worker is paused and takes no tests.
	img.Status = store.ImageChecking
	check, err := a.buildServer(ctx, st, b, store.CloudPurposeCheck, "checks server image "+img.Name, made.ID, est)
	if err != nil {
		return err
	}
	logf("starting server %s from the new image", check.ID)
	a.goCreate(check.ID)
	for {
		if !b.wait(ctx, a.buildPoll) {
			return ctx.Err()
		}
		s, err := a.store.GetCloudServer(ctx, check.ID)
		if err != nil {
			return err
		}
		if !s.Active() {
			return fmt.Errorf("the server started from the image failed: %s", s.EndReason)
		}
		if s.WorkerAt == 0 {
			continue
		}
		img.StartMs = s.WorkerAt - s.ProviderCreatedAt
		logf("its worker signed in after %s", since(s.ProviderCreatedAt, s.WorkerAt))
		report, err := a.readReport(ctx, p, s)
		if err != nil {
			return fmt.Errorf("cannot read which images the server has: %w", err)
		}
		return checkReport(report)
	}
}

func (b *imageBuild) wait(ctx context.Context, d time.Duration) bool {
	sleep(ctx, d)
	return ctx.Err() == nil
}

// roomForBuild returns the price of a server, if the budget has room for the
// two a build needs.
func (a *Autoscaler) roomForBuild(ctx context.Context, st Settings) (float64, error) {
	if st.MonthlyBudget <= 0 {
		return 0, nil
	}
	price, err := a.newServerPrice(ctx, st)
	if err != nil {
		return 0, fmt.Errorf("the price of a server is unknown, so the monthly budget cannot be checked: %w", err)
	}
	b := a.budgetLeft(ctx, st, time.Now())
	if b.room(price) < 2 {
		return 0, fmt.Errorf("the monthly budget has no room for a build (%.2f %s left)", max(b.left, 0), b.cur)
	}
	return price, nil
}

// buildServer records a server of the build, so its cost counts and it is
// deleted whatever happens to the build.
func (a *Autoscaler) buildServer(ctx context.Context, st Settings, b *imageBuild, purpose, reason, image string, est float64) (*store.CloudServer, error) {
	s := &store.CloudServer{
		ID: "ci-" + randHex(4), Provider: st.Provider, Status: store.CloudRequested, Reason: reason, Purpose: purpose, Image: image,
		CreatedAt: store.Now(), Currency: a.currency(st), HourlyPrice: est,
	}
	a.mu.Lock()
	b.servers[s.ID] = true
	a.mu.Unlock()
	if err := a.store.InsertCloudServer(ctx, s); err != nil {
		return nil, err
	}
	a.event(ctx, s.ID, "server", "requested: "+reason, nil)
	return s, nil
}

func (a *Autoscaler) waitStopped(ctx context.Context, p Provider, serverID, instanceID string) error {
	limit := time.Now().Add(provisionLimit)
	for time.Now().Before(limit) {
		if s, err := a.store.GetCloudServer(ctx, serverID); err == nil && !s.Active() {
			return errors.New("the server was deleted during the build: " + s.EndReason)
		}
		if insts, err := p.List(ctx); err == nil {
			for _, in := range insts {
				if in.ID != instanceID {
					continue
				}
				switch in.State {
				case StateStopped:
					return nil
				case StateTerminated:
					return errors.New("the server was deleted at the provider during the build")
				}
			}
		}
		sleep(ctx, a.buildPoll)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return fmt.Errorf("the server did not finish within %s", roundDur(provisionLimit))
}

// imageReporter is for providers whose servers have no SSH.
type imageReporter interface {
	ImageReport(ctx context.Context, instanceID string) (string, error)
}

func (a *Autoscaler) readReport(ctx context.Context, p Provider, s *store.CloudServer) (string, error) {
	if r, ok := p.(imageReporter); ok {
		return r.ImageReport(ctx, s.ProviderID)
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(s.HostKey))
	if err != nil {
		return "", err
	}
	client, err := (&tunnel{addr: joinHostPort(s.PublicIP, "22"), hostKey: key, signer: a.signer}).dial(ctx)
	if err != nil {
		return "", err
	}
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { client.Close() })
	defer stop()
	timeout := time.AfterFunc(30*time.Second, func() { client.Close() })
	defer timeout.Stop()
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	out, err := session.Output("report") // the server runs the one command it allows
	return string(out), err
}

func checkReport(report string) error {
	var failed []string
	ok := 0
	for _, line := range strings.Split(report, "\n") {
		if name, found := strings.CutPrefix(line, "failed "); found {
			failed = append(failed, name)
		} else if strings.HasPrefix(line, "ok ") {
			ok++
		}
	}
	switch {
	case len(failed) > 0:
		return fmt.Errorf("could not be pulled: %s", strings.Join(failed, ", "))
	case ok == 0:
		return errors.New("the image holds no container images")
	}
	return nil
}

// pruneImages keeps the newest images and deletes the rest, including those of
// failed builds and of builds that died with the hub.
func (a *Autoscaler) pruneImages(ctx context.Context, p Provider) {
	ready, err := a.store.ReadyCloudImages(ctx, p.Name())
	if err != nil {
		return
	}
	keep := map[string]bool{}
	for i := range ready {
		if i < imagesKept {
			keep[ready[i].ImageID] = true
			continue
		}
		ready[i].Status = store.ImageDeleted
		if a.store.SaveCloudImage(ctx, &ready[i]) != nil {
			return
		}
	}
	images, err := p.ListImages(ctx, a.hubImageKind())
	if err != nil {
		a.log.Warn("cannot list server images", "provider", p.Name(), "err", err)
		return
	}
	there := map[string]bool{}
	for _, i := range images {
		there[i.ID] = true
	}
	for i := range ready {
		// Deleted by hand at the provider: servers must not try to start from it.
		if r := &ready[i]; keep[r.ImageID] && !there[r.ImageID] && time.Since(time.UnixMilli(r.FinishedAt)) > reconcileGrace && r.FinishedAt > 0 {
			r.Status, r.Error = store.ImageDeleted, "the image is no longer at the provider"
			a.store.SaveCloudImage(ctx, r)
		}
	}
	for _, i := range images {
		if keep[i.ID] {
			continue
		}
		if err := p.DeleteImage(ctx, i.ID); err != nil {
			a.event(ctx, "", "error", fmt.Sprintf("cannot delete the old server image %s", i.ID), errData(err))
			continue
		}
		a.event(ctx, "", "decision", fmt.Sprintf("deleted the old server image %s (%s)", i.Name, i.ID), nil)
	}
}

// ── schedule ────────────────────────────────────────────────────────────────

// imageTick starts the nightly build in the first quiet moment after its time,
// and cleans up images hourly.
func (a *Autoscaler) imageTick(ctx context.Context, now time.Time) {
	if a.building("") {
		return
	}
	if now.Sub(a.lastPrune) >= time.Hour {
		a.lastPrune = now
		if a.claim("~images") {
			go func() {
				defer a.release("~images")
				ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
				defer cancel()
				for _, p := range a.cfg.Providers {
					if !a.building("") {
						a.pruneImages(ctx, p)
					}
				}
			}()
		}
		return
	}
	st := a.Settings()
	if !st.ImageAuto || a.provider(st.Provider) == nil || a.isBusy("~images") {
		return
	}
	night, ok := nightOf(st.ImageBuildAt, now)
	if !ok || night == a.nightDone {
		return
	}
	if a.store.GetSetting(ctx, nightKey) == night {
		a.nightDone = night
		return
	}
	if a.queueDepth(ctx) > 0 {
		return
	}
	servers, err := a.store.ListCloudServers(ctx, now.UnixMilli())
	if err != nil {
		return
	}
	for i := range servers {
		if servers[i].Active() {
			return
		}
	}
	// Decided before the build: a hub that restarts in it does not try all night.
	if a.store.SetSetting(ctx, nightKey, night) != nil {
		return
	}
	a.nightDone = night
	if _, err := a.startBuild(ctx, "nightly", true); err != nil {
		a.event(ctx, "", "error", "the nightly server image build did not start: "+err.Error(), nil)
	}
}

// nightOf returns the day the current night began on; false outside the hours
// in which a nightly build may start.
func nightOf(at string, now time.Time) (string, bool) {
	t, err := time.Parse("15:04", at)
	if err != nil {
		return "", false
	}
	start := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
	if now.Before(start) {
		start = start.AddDate(0, 0, -1)
	}
	return start.Format("2006-01-02"), now.Sub(start) < nightLength
}
