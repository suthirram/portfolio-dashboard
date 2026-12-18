package services

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.uber.org/zap"

	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/logging"
	"portfolio-dashboard/internal/persistence"
)

// LogoService owns company logos (PRD-020 / DD-020): the viewer's symbol →
// logo map, uploads, and serving media.
type LogoService struct {
	companies *persistence.CompanyStore
	media     *persistence.MediaStore
	holdings  *persistence.HoldingStore
	watchlist *persistence.WatchlistStore
	runner    txRunner
	logger    *zap.Logger
	now       func() time.Time
}

// NewLogoService wires a LogoService.
func NewLogoService(companies *persistence.CompanyStore, media *persistence.MediaStore, holdings *persistence.HoldingStore, watchlist *persistence.WatchlistStore, runner txRunner, logger *zap.Logger) *LogoService {
	return &LogoService{companies: companies, media: media, holdings: holdings, watchlist: watchlist, runner: runner, logger: logger,
		now: func() time.Time { return time.Now().UTC() }}
}

func (s *LogoService) log(ctx context.Context) *zap.Logger {
	return logging.FromContextOr(ctx, s.logger)
}

// normalizeSymbols upper-cases, trims and de-duplicates, dropping blanks.
func normalizeSymbols(symbols []string) []string {
	seen := make(map[string]bool, len(symbols))
	out := make([]string, 0, len(symbols))
	for _, symbol := range symbols {
		key := domain.NormalizeSymbol(symbol)
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out
}

// Map returns viewer's entries for symbols, or for every symbol they hold
// when symbols is empty. Symbols with no logo state (New) are omitted.
func (s *LogoService) Map(ctx context.Context, viewer *domain.User, symbols []string) (_ map[string]LogoEntry, retErr error) {
	ctx, span := tracer.Start(ctx, "LogoService.Map")
	defer endSpan(span, &retErr)
	if len(symbols) == 0 {
		held, err := s.holdings.ListByUser(ctx, viewer.ID)
		if err != nil {
			return nil, err
		}
		for _, holding := range held {
			symbols = append(symbols, holding.Symbol)
		}
	}
	keys := normalizeSymbols(symbols)
	companies, err := s.companies.BySymbols(ctx, keys)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]bool, len(keys))
	for _, key := range keys {
		wanted[key] = true
	}
	out := make(map[string]LogoEntry)
	for index := range companies {
		company := &companies[index]
		if company.Display() == domain.DisplayNew {
			continue
		}
		entry := entryFor(company, viewer.ID)
		for _, symbol := range company.Symbols {
			if wanted[symbol] {
				out[symbol] = entry
			}
		}
	}
	return out, nil
}

// companyFor returns the company symbol links to, or nil when unknown.
func (s *LogoService) companyFor(ctx context.Context, symbol string) (*domain.Company, error) {
	company, err := s.companies.BySymbol(ctx, symbol)
	if errors.Is(err, persistence.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &company, nil
}

// LogoPut is one PUT /logos/{symbol}: an image (a super-admin decision or a
// user's suggestion) and/or, for the super admin, a rename, a new symbol
// list, or approval of the pending image they reviewed.
type LogoPut struct {
	Image    []byte
	HasImage bool
	Name     *string
	Symbols  []string // nil = unchanged; otherwise the full new list
	// ExpectSymbols, when set with Symbols, is the list the caller saw; a
	// company that has moved on is ErrLogoChanged, not overwritten.
	ExpectSymbols []string
	ApproveId     *primitive.ObjectID // approve this pending image; excludes Image
}

func (put LogoPut) editing() bool { return put.Name != nil || put.Symbols != nil }

// Put applies one PUT for caller. Everything that can be refused (the role
// and state decisions, the edit's fields, the image) is checked before any
// write, and every write runs in one transaction, so a failed request
// changes nothing: never a rename applied beside a rejected image.
func (s *LogoService) Put(ctx context.Context, caller *domain.User, symbol string, put LogoPut) (_ LogoEntry, retErr error) {
	ctx, span := tracer.Start(ctx, "LogoService.Put")
	defer endSpan(span, &retErr)
	logger := s.log(ctx)
	key := domain.NormalizeSymbol(symbol)
	approving := put.ApproveId != nil
	if key == "" || (!put.HasImage && !put.editing() && !approving) || (approving && put.HasImage) {
		return LogoEntry{}, ErrLogoInvalid
	}
	if err := normalizeEdit(&put); err != nil {
		return LogoEntry{}, err
	}
	// The company is read and every decision taken inside the transaction:
	// a concurrent change then conflicts and WithTransaction re-runs this
	// with fresh state, instead of acting on a stale decision. The image is
	// decoded after the decision (a forbidden caller never costs a decode)
	// and before any write, at most once across retries.
	var normalized *NormalizedLogo
	var entry LogoEntry
	err := s.runner.InTransaction(ctx, func(ctx context.Context) error {
		company, err := s.companyFor(ctx, key)
		if err != nil {
			return err
		}
		if put.editing() {
			if _, err := decideLogo(caller, company, LogoRequest{Action: ActionEditCompany}); err != nil {
				return err
			}
			if put.Symbols != nil && put.ExpectSymbols != nil && symbolsChanged(company, put.ExpectSymbols) {
				return ErrLogoChanged
			}
		}
		if approving {
			if _, err := decideLogo(caller, company, LogoRequest{Action: ActionApprove, ApproveId: *put.ApproveId}); err != nil {
				return err
			}
		}
		var op LogoOp
		if put.HasImage {
			if op, err = decideLogo(caller, company, LogoRequest{Action: ActionUpload}); err != nil {
				return err
			}
			if op == OpSuggest {
				if err := s.requireHeld(ctx, caller.ID, key); err != nil {
					return err
				}
			}
			if normalized == nil {
				decoded, err := NormalizeLogo(put.Image)
				if err != nil {
					return err
				}
				normalized = &decoded
			}
		}
		now := s.now()
		current := company
		if put.editing() {
			edited, err := s.applyEdit(ctx, key, company, put, now)
			if err != nil {
				return err
			}
			current = &edited
		}
		if approving {
			entry, err = s.approve(ctx, *current, *put.ApproveId, caller.ID, now)
			return err
		}
		if !put.HasImage {
			entry = entryFor(current, caller.ID)
			return nil
		}
		mediaId, err := s.media.Put(ctx, domain.Media{Hash: normalized.Hash, ContentType: "image/png", Bytes: normalized.PNG,
			Width: normalized.Width, Height: normalized.Height, Size: len(normalized.PNG), UploadedBy: caller.ID, CreatedAt: now})
		if err != nil {
			return err
		}
		switch op {
		case OpSetDecided:
			entry, err = s.setDecided(ctx, key, current, &mediaId, caller.ID, now)
			return err
		case OpSuggest:
			entry, err = s.suggest(ctx, key, current, domain.PendingLogo{MediaId: mediaId, SubmittedBy: caller.ID, SubmittedAt: now})
			return err
		}
		return ErrLogoForbidden
	})
	if err != nil {
		return LogoEntry{}, err
	}
	logger.Info("logo put", zap.String("symbol", key), zap.Bool("image", put.HasImage), zap.Bool("edit", put.editing()),
		zap.String("by", caller.ID.Hex()))
	return entry, nil
}

// setDecided makes mediaId (nil = removed) the super admin's decision for
// key, creating the company when the symbol is unknown, then drops images
// the company no longer references.
func (s *LogoService) setDecided(ctx context.Context, key string, company *domain.Company, mediaId *primitive.ObjectID, decidedBy primitive.ObjectID, now time.Time) (LogoEntry, error) {
	if company == nil {
		name, err := s.newCompanyName(ctx, key)
		if err != nil {
			return LogoEntry{}, err
		}
		created := domain.Company{Name: name, Symbols: []string{key}, State: domain.LogoDecided, MediaId: mediaId,
			DecidedBy: &decidedBy, DecidedAt: &now, CreatedAt: now, UpdatedAt: now}
		if err := s.companies.Insert(ctx, &created); err != nil {
			return LogoEntry{}, err
		}
		return entryFor(&created, decidedBy), nil
	}
	before, err := s.companies.SetDecided(ctx, company.Id, mediaId, decidedBy, now)
	if err != nil {
		return LogoEntry{}, err
	}
	if err := s.dropUnreferenced(ctx, droppedMedia(before, mediaId)); err != nil {
		return LogoEntry{}, err
	}
	after := before
	after.State, after.MediaId, after.Pending = domain.LogoDecided, mediaId, nil
	return entryFor(&after, decidedBy), nil
}

// requireHeld refuses a suggestion for a symbol userId doesn't hold, so a
// user can only suggest logos for their own holdings.
func (s *LogoService) requireHeld(ctx context.Context, userId primitive.ObjectID, symbol string) error {
	held, err := s.holdings.ListByUser(ctx, userId)
	if err != nil {
		return err
	}
	for _, holding := range held {
		if domain.NormalizeSymbol(holding.Symbol) == symbol {
			return nil
		}
	}
	return ErrLogoForbidden
}

// newCompanyName names a company created for symbol, whoever creates it
// (a suggestion, an admin upload or a link): the name most holders gave the
// symbol, which the New tab shows, else the symbol.
func (s *LogoService) newCompanyName(ctx context.Context, symbol string) (string, error) {
	holderName, err := s.holdings.SymbolName(ctx, symbol)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(holderName) == "" {
		// Nobody holds it: a watched symbol is named by its watchlist entry.
		holderName, err = s.watchlist.SymbolName(ctx, symbol)
		if err != nil {
			return "", err
		}
	}
	return suggestedName(holderName, symbol), nil
}

// suggestedName is holderName trimmed, else symbol.
func suggestedName(holderName, symbol string) string {
	if name := strings.TrimSpace(holderName); name != "" {
		return name
	}
	return symbol
}

// suggest records pending as key's suggestion, creating the company when
// the symbol is unknown; a replaced own suggestion drops its old image. A
// lost race (someone else's suggestion or a decision landed first) is
// ErrLogoAwaitingReview.
func (s *LogoService) suggest(ctx context.Context, key string, company *domain.Company, pending domain.PendingLogo) (LogoEntry, error) {
	if company == nil {
		name, err := s.newCompanyName(ctx, key)
		if err != nil {
			return LogoEntry{}, err
		}
		created := domain.Company{Name: name, Symbols: []string{key}, State: domain.LogoPending, Pending: &pending,
			CreatedAt: pending.SubmittedAt, UpdatedAt: pending.SubmittedAt}
		if err := s.companies.Insert(ctx, &created); err != nil {
			if errors.Is(err, persistence.ErrDuplicate) {
				return LogoEntry{}, ErrLogoAwaitingReview
			}
			return LogoEntry{}, err
		}
		return entryFor(&created, pending.SubmittedBy), nil
	}
	before, err := s.companies.SetPending(ctx, company.Id, pending)
	if errors.Is(err, persistence.ErrNotFound) {
		return LogoEntry{}, ErrLogoAwaitingReview
	}
	if err != nil {
		return LogoEntry{}, err
	}
	if err := s.dropUnreferenced(ctx, droppedMedia(before, &pending.MediaId)); err != nil {
		return LogoEntry{}, err
	}
	after := before
	after.State, after.Pending = domain.LogoPending, &pending
	return entryFor(&after, pending.SubmittedBy), nil
}

// approve makes the reviewed pending image company's live logo. If the
// submitter replaced it after review, the guarded update matches nothing
// and the result is ErrLogoStale.
func (s *LogoService) approve(ctx context.Context, company domain.Company, reviewedId, decidedBy primitive.ObjectID, now time.Time) (LogoEntry, error) {
	before, err := s.companies.Approve(ctx, company.Id, reviewedId, decidedBy, now)
	if errors.Is(err, persistence.ErrNotFound) {
		return LogoEntry{}, ErrLogoStale
	}
	if err != nil {
		return LogoEntry{}, err
	}
	after := before
	after.State, after.MediaId, after.Pending = domain.LogoDecided, &reviewedId, nil
	return entryFor(&after, decidedBy), nil
}

// droppedMedia lists the images before referenced that keep does not.
func droppedMedia(before domain.Company, keep *primitive.ObjectID) []primitive.ObjectID {
	var dropped []primitive.ObjectID
	if before.MediaId != nil && (keep == nil || *before.MediaId != *keep) {
		dropped = append(dropped, *before.MediaId)
	}
	if before.Pending != nil && (keep == nil || before.Pending.MediaId != *keep) {
		dropped = append(dropped, before.Pending.MediaId)
	}
	return dropped
}

// dropUnreferenced deletes each image no company references any more. It
// checks references instead of keeping counters, which drift (DD-020 §5).
func (s *LogoService) dropUnreferenced(ctx context.Context, mediaIds []primitive.ObjectID) error {
	for _, mediaId := range mediaIds {
		referencing, err := s.companies.ByMedia(ctx, mediaId)
		if err != nil {
			return err
		}
		if len(referencing) == 0 {
			if err := s.media.Delete(ctx, mediaId); err != nil {
				return err
			}
		}
	}
	return nil
}

// normalizeEdit cleans a rename and a symbol list in place: symbols are
// normalized and must leave at least one; a name must not be blank.
func normalizeEdit(put *LogoPut) error {
	if put.Symbols != nil {
		put.Symbols = normalizeSymbols(put.Symbols)
		if len(put.Symbols) == 0 {
			return ErrLogoInvalid
		}
	}
	if put.ExpectSymbols != nil {
		put.ExpectSymbols = normalizeSymbols(put.ExpectSymbols)
	}
	if put.Name != nil {
		trimmed := strings.TrimSpace(*put.Name)
		if trimmed == "" {
			return ErrLogoInvalid
		}
		put.Name = &trimmed
	}
	return nil
}

// applyEdit renames key's company or replaces its symbols, creating the
// company (state none) when the symbol is unknown, which is how a New
// symbol gets linked. A symbol linked elsewhere returns ErrDuplicate.
func (s *LogoService) applyEdit(ctx context.Context, key string, company *domain.Company, put LogoPut, now time.Time) (domain.Company, error) {
	if put.Symbols != nil {
		// A symbol sitting on an open (state none) company, such as one
		// reopened by a rejected suggestion, moves with the link instead of
		// colliding with it on the unique symbols index.
		var keep primitive.ObjectID
		if company != nil {
			keep = company.Id
		}
		if err := s.companies.ReleaseSymbols(ctx, put.Symbols, keep); err != nil {
			return domain.Company{}, err
		}
	}
	if company != nil {
		return s.companies.UpdateDetails(ctx, company.Id, put.Name, put.Symbols, now)
	}
	created := domain.Company{Name: key, Symbols: []string{key}, State: domain.LogoNone, CreatedAt: now, UpdatedAt: now}
	if put.Name != nil {
		created.Name = *put.Name
	} else {
		name, err := s.newCompanyName(ctx, key)
		if err != nil {
			return domain.Company{}, err
		}
		created.Name = name
	}
	if put.Symbols != nil {
		created.Symbols = put.Symbols
	}
	if err := s.companies.Insert(ctx, &created); err != nil {
		return domain.Company{}, err
	}
	return created, nil
}

// Delete steps symbol's company down one level for caller (DD-020 §2):
// remove the logo (locked to letters), or delete the company.
// expect, when set, is the state the caller saw; a company that has moved
// on returns ErrLogoChanged instead of being stepped down again.
func (s *LogoService) Delete(ctx context.Context, caller *domain.User, symbol string, expect *domain.LogoDisplay) (_ LogoEntry, retErr error) {
	ctx, span := tracer.Start(ctx, "LogoService.Delete")
	defer endSpan(span, &retErr)
	logger := s.log(ctx)
	key := domain.NormalizeSymbol(symbol)
	var entry LogoEntry
	// Read and decide inside the transaction (see Put): an upload committing
	// in between must turn "delete company" back into "remove logo", not
	// delete a company that just got a logo.
	err := s.runner.InTransaction(ctx, func(ctx context.Context) error {
		company, err := s.companyFor(ctx, key)
		if err != nil {
			return err
		}
		if expect != nil && company.Display() != *expect {
			return ErrLogoChanged
		}
		op, err := decideLogo(caller, company, LogoRequest{Action: ActionDelete})
		if err != nil {
			return err
		}
		switch op {
		case OpRemove:
			entry, err = s.setDecided(ctx, key, company, nil, caller.ID, s.now())
			return err
		case OpReject, OpWithdraw:
			// Reject (super admin) or withdraw (submitter): back to None,
			// open for one new suggestion; the image goes if unreferenced.
			var submittedBy *primitive.ObjectID
			if op == OpWithdraw {
				submittedBy = &caller.ID
			}
			before, err := s.companies.ClearPending(ctx, company.Id, submittedBy, s.now())
			if errors.Is(err, persistence.ErrNotFound) {
				return ErrLogoNotPending
			}
			if err != nil {
				return err
			}
			entry = LogoEntry{Display: domain.DisplayNew}
			return s.dropUnreferenced(ctx, droppedMedia(before, nil))
		case OpDeleteCompany:
			if err := s.companies.Delete(ctx, company.Id); err != nil {
				return err
			}
			entry = LogoEntry{Display: domain.DisplayNew}
			return s.dropUnreferenced(ctx, droppedMedia(*company, nil))
		}
		return ErrLogoForbidden
	})
	if err != nil {
		return LogoEntry{}, err
	}
	logger.Info("logo delete step", zap.String("symbol", key), zap.String("result", string(entry.Display)), zap.String("by", caller.ID.Hex()))
	return entry, nil
}

// LogoListing is one tab of the Logos page.
type LogoListing struct {
	Companies  []domain.Company
	NewSymbols []persistence.SymbolCount
}

// List returns one Logos-page tab; super admin only. The role check comes
// before the unscoped HeldSymbols read.
func (s *LogoService) List(ctx context.Context, caller *domain.User, display domain.LogoDisplay) (_ LogoListing, retErr error) {
	ctx, span := tracer.Start(ctx, "LogoService.List")
	defer endSpan(span, &retErr)
	if !caller.IsSuperAdmin() {
		return LogoListing{}, ErrLogoForbidden
	}
	if display != domain.DisplayNew {
		companies, err := s.companies.ByDisplay(ctx, display)
		return LogoListing{Companies: companies}, err
	}
	held, err := s.holdings.HeldSymbols(ctx)
	if err != nil {
		return LogoListing{}, err
	}
	watched, err := s.watchlist.WatchedSymbols(ctx)
	if err != nil {
		return LogoListing{}, err
	}
	held = mergeSymbolCounts(held, watched)
	symbols := make([]string, 0, len(held))
	for _, count := range held {
		symbols = append(symbols, count.Symbol)
	}
	linked, err := s.companies.BySymbols(ctx, symbols)
	if err != nil {
		return LogoListing{}, err
	}
	return LogoListing{NewSymbols: newSymbols(held, linked)}, nil
}

// mergeSymbolCounts is the union of held and watched symbols, sorted by
// symbol: a symbol in both appears once with its counts added, named by its
// holders when they typed a name, else by the watchlist entry.
func mergeSymbolCounts(held, watched []persistence.SymbolCount) []persistence.SymbolCount {
	merged := make(map[string]persistence.SymbolCount, len(held)+len(watched))
	for _, count := range held {
		merged[count.Symbol] = count
	}
	for _, count := range watched {
		existing, ok := merged[count.Symbol]
		if !ok {
			merged[count.Symbol] = count
			continue
		}
		existing.Holders += count.Holders
		if strings.TrimSpace(existing.Name) == "" {
			existing.Name = count.Name
		}
		merged[count.Symbol] = existing
	}
	out := make([]persistence.SymbolCount, 0, len(merged))
	for _, count := range merged {
		out = append(out, count)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	return out
}

// newSymbols keeps the held symbols whose company (if any) has no logo
// state yet: the Logos page's New tab.
func newSymbols(held []persistence.SymbolCount, linked []domain.Company) []persistence.SymbolCount {
	settled := make(map[string]bool)
	for index := range linked {
		if linked[index].Display() != domain.DisplayNew {
			for _, symbol := range linked[index].Symbols {
				settled[symbol] = true
			}
		}
	}
	var out []persistence.SymbolCount
	for _, count := range held {
		if !settled[count.Symbol] {
			out = append(out, count)
		}
	}
	return out
}

// Media returns an image viewer may see; ErrLogoNotFound otherwise, so
// pending images are not enumerable.
func (s *LogoService) Media(ctx context.Context, viewer *domain.User, mediaId primitive.ObjectID) (_ domain.Media, retErr error) {
	ctx, span := tracer.Start(ctx, "LogoService.Media")
	defer endSpan(span, &retErr)
	referencing, err := s.companies.ByMedia(ctx, mediaId)
	if err != nil {
		return domain.Media{}, err
	}
	if !mediaVisible(referencing, mediaId, viewer) {
		return domain.Media{}, ErrLogoNotFound
	}
	media, err := s.media.Get(ctx, mediaId)
	if errors.Is(err, persistence.ErrNotFound) {
		return domain.Media{}, ErrLogoNotFound
	}
	return media, err
}
