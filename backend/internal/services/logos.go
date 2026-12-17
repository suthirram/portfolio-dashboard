package services

import (
	"context"
	"errors"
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
	runner    txRunner
	logger    *zap.Logger
	now       func() time.Time
}

// NewLogoService wires a LogoService.
func NewLogoService(companies *persistence.CompanyStore, media *persistence.MediaStore, holdings *persistence.HoldingStore, runner txRunner, logger *zap.Logger) *LogoService {
	return &LogoService{companies: companies, media: media, holdings: holdings, runner: runner, logger: logger,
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

// Upload stores raw as symbol's logo for caller, per decideLogo. It decides
// before decoding, so a forbidden caller never costs an image decode; the
// media and company writes share one transaction.
func (s *LogoService) Upload(ctx context.Context, caller *domain.User, symbol string, raw []byte) (_ LogoEntry, retErr error) {
	ctx, span := tracer.Start(ctx, "LogoService.Upload")
	defer endSpan(span, &retErr)
	logger := s.log(ctx)
	key := domain.NormalizeSymbol(symbol)
	if key == "" {
		return LogoEntry{}, ErrLogoInvalid
	}
	company, err := s.companyFor(ctx, key)
	if err != nil {
		return LogoEntry{}, err
	}
	op, err := decideLogo(caller, company, LogoRequest{Action: ActionUpload})
	if err != nil {
		return LogoEntry{}, err
	}
	normalized, err := NormalizeLogo(raw)
	if err != nil {
		return LogoEntry{}, err
	}
	var entry LogoEntry
	err = s.runner.InTransaction(ctx, func(ctx context.Context) error {
		now := s.now()
		mediaId, err := s.media.Put(ctx, domain.Media{Hash: normalized.Hash, ContentType: "image/png", Bytes: normalized.PNG,
			Width: normalized.Width, Height: normalized.Height, Size: len(normalized.PNG), UploadedBy: caller.ID, CreatedAt: now})
		if err != nil {
			return err
		}
		if op == OpSetDecided {
			entry, err = s.setDecided(ctx, key, company, &mediaId, caller.ID, now)
			return err
		}
		return ErrLogoForbidden
	})
	if err != nil {
		return LogoEntry{}, err
	}
	logger.Info("logo uploaded", zap.String("symbol", key), zap.String("by", caller.ID.Hex()))
	return entry, nil
}

// setDecided makes mediaId (nil = removed) the super admin's decision for
// key, creating the company when the symbol is unknown, then drops images
// the company no longer references.
func (s *LogoService) setDecided(ctx context.Context, key string, company *domain.Company, mediaId *primitive.ObjectID, decidedBy primitive.ObjectID, now time.Time) (LogoEntry, error) {
	if company == nil {
		created := domain.Company{Name: key, Symbols: []string{key}, State: domain.LogoDecided, MediaId: mediaId,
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
