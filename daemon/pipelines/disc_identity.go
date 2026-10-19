package pipelines

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jumpingmushroom/DiscEcho/daemon/state"
)

// DiscIdentityStore is the slice of *state.Store a handler needs to
// persist an identity it learns mid-pipeline (e.g. a post-rip Redump MD5
// match). Without it the match only lives on the in-memory disc and the
// row keeps its pre-rip (often empty) title.
type DiscIdentityStore interface {
	UpdateDiscMetadata(ctx context.Context, id, title string, year int, provider, metadataID string) error
	UpdateDiscCandidates(ctx context.Context, id string, cands []state.Candidate) error
}

// PersistDiscIdentity writes disc's title/year/provider/metadata id and
// candidates back to its row. Nil store is a no-op; failures are logged
// and swallowed — the rip itself already succeeded.
func PersistDiscIdentity(ctx context.Context, st DiscIdentityStore, disc *state.Disc) {
	if st == nil || disc == nil || disc.ID == "" {
		return
	}
	if err := st.UpdateDiscMetadata(ctx, disc.ID, disc.Title, disc.Year, disc.MetadataProvider, disc.MetadataID); err != nil {
		slog.Warn("persist post-rip disc metadata", "disc", disc.ID, "err", err)
	}
	if err := st.UpdateDiscCandidates(ctx, disc.ID, disc.Candidates); err != nil {
		slog.Warn("persist post-rip disc candidates", "disc", disc.ID, "err", err)
	}
}

// OutputTitle is the title used to render an output path. An
// unidentified disc has an empty title, which would render every such
// disc to the same path and fail the second one at move after a full
// rip; fall back to a per-disc unique name instead.
func OutputTitle(disc *state.Disc) string {
	if disc.Title != "" {
		return disc.Title
	}
	id := disc.ID
	if len(id) > 8 {
		id = id[:8]
	}
	return fmt.Sprintf("Unknown %s %s", disc.Type, id)
}
