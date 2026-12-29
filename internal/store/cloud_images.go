package store

import (
	"context"
	"encoding/json"
)

// Statuses of a server image the hub builds, in order.
const (
	ImageCollecting = "collecting" // finding out what goes in
	ImageBuilding   = "building"   // a server pulls the images
	ImageSaving     = "saving"     // the provider makes an image of its disk
	ImageChecking   = "checking"   // a server starts from it
	ImageReady      = "ready"
	ImageFailed     = "failed"
	ImageCancelled  = "cancelled"
	ImageDeleted    = "deleted" // was ready once
)

// CloudImage is one build of a server image.
type CloudImage struct {
	ID         int64           `json:"id"`
	Provider   string          `json:"provider"`
	Status     string          `json:"status"`
	Trigger    string          `json:"trigger"` // "nightly" or who started it
	Name       string          `json:"name"`
	ImageID    string          `json:"image_id"` // at the provider
	SizeGB     float64         `json:"size_gb"`
	Contents   json.RawMessage `json:"contents"` // cloud.ImageContents
	Digest     string          `json:"-"`        // of the contents, to see changes
	Log        string          `json:"log,omitempty"`
	Error      string          `json:"error"`
	StartMs    int64           `json:"start_ms"` // server created → worker signed in, measured by the check
	CreatedAt  int64           `json:"created_at"`
	FinishedAt int64           `json:"finished_at"`
}

const imageCols = `id,provider,status,trigger,name,image_id,size_gb,contents,digest,log,error,start_ms,created_at,finished_at`

func scanImage(row interface{ Scan(...any) error }) (*CloudImage, error) {
	var i CloudImage
	var contents string
	err := row.Scan(&i.ID, &i.Provider, &i.Status, &i.Trigger, &i.Name, &i.ImageID, &i.SizeGB, &contents, &i.Digest, &i.Log,
		&i.Error, &i.StartMs, &i.CreatedAt, &i.FinishedAt)
	if err != nil {
		return nil, notFound(err)
	}
	i.Contents = json.RawMessage("null")
	if contents != "" {
		i.Contents = json.RawMessage(contents)
	}
	return &i, nil
}

func (s *Store) CreateCloudImage(ctx context.Context, i *CloudImage) error {
	i.CreatedAt = Now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO cloud_images(provider,status,trigger,created_at) VALUES(?,?,?,?)`,
		i.Provider, i.Status, i.Trigger, i.CreatedAt)
	if err == nil {
		i.ID, err = res.LastInsertId()
	}
	return err
}

func (s *Store) SaveCloudImage(ctx context.Context, i *CloudImage) error {
	_, err := s.db.ExecContext(ctx, `UPDATE cloud_images SET status=?,name=?,image_id=?,size_gb=?,contents=?,digest=?,log=?,error=?,start_ms=?,finished_at=? WHERE id=?`,
		i.Status, i.Name, i.ImageID, i.SizeGB, string(i.Contents), i.Digest, i.Log, i.Error, i.StartMs, i.FinishedAt, i.ID)
	return err
}

func (s *Store) GetCloudImage(ctx context.Context, id int64) (*CloudImage, error) {
	return scanImage(s.db.QueryRowContext(ctx, `SELECT `+imageCols+` FROM cloud_images WHERE id=?`, id))
}

// ListCloudImages returns the latest builds, newest first.
func (s *Store) ListCloudImages(ctx context.Context, limit int) ([]CloudImage, error) {
	return s.cloudImages(ctx, `ORDER BY id DESC LIMIT ?`, limit)
}

// ReadyCloudImages returns the images servers can start from, newest first.
func (s *Store) ReadyCloudImages(ctx context.Context, provider string) ([]CloudImage, error) {
	return s.cloudImages(ctx, `WHERE provider=? AND status=? ORDER BY id DESC`, provider, ImageReady)
}

func (s *Store) cloudImages(ctx context.Context, where string, args ...any) ([]CloudImage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+imageCols+` FROM cloud_images `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CloudImage{}
	for rows.Next() {
		i, err := scanImage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, rows.Err()
}

func (s *Store) DeleteCloudImage(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM cloud_images WHERE id=?`, id)
	return err
}

// FailInterruptedCloudImages closes the builds a previous process left behind.
func (s *Store) FailInterruptedCloudImages(ctx context.Context, why string) {
	s.db.ExecContext(ctx, `UPDATE cloud_images SET status=?,error=?,finished_at=? WHERE status IN (?,?,?,?)`,
		ImageFailed, why, Now(), ImageCollecting, ImageBuilding, ImageSaving, ImageChecking)
}
