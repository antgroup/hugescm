package git

// backend_zeta_remotes.go maps zeta's single configured remote onto the
// shared remote vocabulary: it is exposed as "origin", management edits
// the one core.remote entry (there are no named remotes), and pushing
// tags walks the local tag refs one push at a time (HugeSCM pushes one
// ref per request).

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/modules/zeta/config"
	"github.com/antgroup/hugescm/pkg/transport"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// RemoteList exposes zeta's single configured remote as "origin", the
// namespace its tracking refs already use.
func (b *ZetaBackend) RemoteList(ctx context.Context) ([]Remote, error) {
	url := strings.TrimSpace(b.repo.Core.Remote)
	if url == "" {
		return nil, nil
	}
	return []Remote{{Name: "origin", URL: url}}, nil
}

// zetaRemoteURL normalizes one zeta remote URL through the transport
// parser, matching what `zeta remote set` persists.
func zetaRemoteURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("remote name and URL are required")
	}
	e, err := transport.NewEndpoint(raw, nil)
	if err != nil {
		return "", fmt.Errorf("invalid remote URL: %w", err)
	}
	return e.String(), nil
}

// writeZetaRemote persists core.remote and updates the in-memory copy.
func (b *ZetaBackend) writeZetaRemote(url string) error {
	if err := config.UpdateLocal(b.repo.ZetaDir(), &config.UpdateOptions{
		Values: map[string]any{"core.remote": url},
	}); err != nil {
		return err
	}
	b.repo.Core.Remote = url
	return nil
}

// AddRemote configures zeta's single origin remote when none is set.
func (b *ZetaBackend) AddRemote(ctx context.Context, name, url string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" || strings.TrimSpace(url) == "" {
		return fmt.Errorf("remote name and URL are required")
	}
	if name != plumbing.Origin {
		return fmt.Errorf("zeta repositories use a single remote named origin")
	}
	if strings.TrimSpace(b.repo.Core.Remote) != "" {
		return fmt.Errorf("remote %q already exists", name)
	}
	normalized, err := zetaRemoteURL(url)
	if err != nil {
		return err
	}
	return b.writeZetaRemote(normalized)
}

// RemoveRemote clears the origin remote and its tracking refs.
func (b *ZetaBackend) RemoveRemote(ctx context.Context, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	name = strings.TrimSpace(name)
	if name != plumbing.Origin || strings.TrimSpace(b.repo.Core.Remote) == "" {
		return fmt.Errorf("remote %q does not exist", name)
	}
	if err := config.UnsetLocal(b.repo.ZetaDir(), "core.remote"); err != nil {
		return err
	}
	b.repo.Core.Remote = ""
	db, err := b.repo.References()
	if err != nil {
		return err
	}
	prefix := "refs/remotes/" + plumbing.Origin + "/"
	var drop []*plumbing.Reference
	for _, ref := range db.References() {
		if strings.HasPrefix(string(ref.Name()), prefix) {
			drop = append(drop, ref)
		}
	}
	for _, ref := range drop {
		if err := b.repo.ReferenceRemove(ref); err != nil {
			return err
		}
	}
	return nil
}

// PushTags pushes every local tag to the configured remote.
func (b *ZetaBackend) PushTags(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if strings.TrimSpace(b.repo.Core.Remote) == "" {
		return ErrNoRemote
	}
	tags, err := b.Tags(ctx)
	if err != nil {
		return err
	}
	for _, tag := range tags {
		if err := b.repo.Push(ctx, &zeta.PushOptions{Refspec: "refs/tags/" + tag.Name}); err != nil {
			if errors.Is(err, zeta.ErrPushRejected) {
				return fmt.Errorf("%w: %v", ErrPushRejected, err)
			}
			return err
		}
	}
	return nil
}
