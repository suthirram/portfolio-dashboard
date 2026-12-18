package controllers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"

	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.uber.org/zap"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/auth"
	"portfolio-dashboard/internal/domain"
	"portfolio-dashboard/internal/persistence"
	"portfolio-dashboard/internal/services"
)

// mediaCacheControl caches images forever: media ids are immutable
// (ADR-0005), and private because pending images are per-viewer.
const mediaCacheControl = "private, max-age=31536000, immutable"

// logoUpload is the multipart body of PUT /logos/{symbol}.
type logoUpload struct {
	image    []byte
	hasImage bool
	name     *string
	symbols  []string
	// expectSymbols is the list the caller saw before replacing symbols.
	expectSymbols []string
	approve       *string // media_id: the pending image the super admin approves
}

const (
	// logoTextPartLimit caps a text part (name, one symbol).
	logoTextPartLimit = 256
	// logoMaxSymbolParts caps the symbols a company can be linked to in one
	// request, so repeated parts can't grow the list without bound.
	logoMaxSymbolParts = 50
)

// logoReadError maps a failed body read: hitting the request-size cap
// (httpserver.LogoBodyLimit) is "too large", anything else a bad request.
func logoReadError(err error) error {
	if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
		return services.ErrLogoTooLarge
	}
	return services.ErrLogoInvalid
}

// readLogoUpload reads the parts PUT /logos/{symbol} accepts. The image is
// read through a limit one byte past the cap and an oversized one is refused
// at once, without draining the rest of the part, so a caller can't make the
// server process more than the cap.
func readLogoUpload(reader *multipart.Reader) (logoUpload, error) {
	var upload logoUpload
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return upload, nil
		}
		if err != nil {
			return upload, logoReadError(err)
		}
		switch part.FormName() {
		case "image":
			data, err := io.ReadAll(io.LimitReader(part, services.LogoMaxUploadBytes+1))
			if err != nil {
				return upload, logoReadError(err)
			}
			if len(data) > services.LogoMaxUploadBytes {
				return upload, services.ErrLogoTooLarge
			}
			upload.image, upload.hasImage = data, true
		case "name", "symbols", "expect_symbols", "media_id":
			value, err := io.ReadAll(io.LimitReader(part, logoTextPartLimit+1))
			if err != nil {
				return upload, logoReadError(err)
			}
			if len(value) > logoTextPartLimit {
				return upload, services.ErrLogoInvalid
			}
			text := string(value)
			switch part.FormName() {
			case "name":
				upload.name = &text
			case "media_id":
				upload.approve = &text
			case "expect_symbols":
				if len(upload.expectSymbols) >= logoMaxSymbolParts {
					return upload, services.ErrLogoInvalid
				}
				upload.expectSymbols = append(upload.expectSymbols, text)
			default:
				// Only a symbols part adds to the list, so the count is
				// checked here and field order never matters.
				if len(upload.symbols) >= logoMaxSymbolParts {
					return upload, services.ErrLogoInvalid
				}
				upload.symbols = append(upload.symbols, text)
			}
		}
		part.Close()
	}
}

func logoEntryToAPI(entry services.LogoEntry) api.LogoEntry {
	out := api.LogoEntry{State: api.LogoState(entry.Display)}
	if entry.MediaId != nil {
		out.MediaId = new(entry.MediaId.Hex())
	}
	if entry.Mine {
		out.Mine = new(true)
	}
	return out
}

// logoETag hashes the map body. encoding/json sorts map keys, so equal maps
// always give equal tags.
func logoETag(body api.LogoListResponse) (string, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return `W/"` + hex.EncodeToString(sum[:8]) + `"`, nil
}

func (h *Controller) ListLogos(ctx context.Context, request api.ListLogosRequestObject) (api.ListLogosResponseObject, error) {
	caller, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNotLoggedIn
	}
	if request.Params.State != nil {
		return h.listLogoTab(ctx, caller, domain.LogoDisplay(*request.Params.State))
	}
	var symbols []string
	if request.Params.Symbols != nil {
		symbols = strings.Split(*request.Params.Symbols, ",")
	}
	entries, err := h.logos.Map(ctx, caller, symbols)
	if err != nil {
		h.reqLog(ctx).Error("logo map failed", zap.Error(err))
		return nil, err
	}
	logos := make(map[string]api.LogoEntry, len(entries))
	for symbol, entry := range entries {
		logos[symbol] = logoEntryToAPI(entry)
	}
	body := api.LogoListResponse{Logos: &logos}
	etag, err := logoETag(body)
	if err != nil {
		return nil, err
	}
	if request.Params.IfNoneMatch != nil && *request.Params.IfNoneMatch == etag {
		return api.ListLogos304Response{}, nil
	}
	return api.ListLogos200JSONResponse{Body: body, Headers: api.ListLogos200ResponseHeaders{ETag: &etag}}, nil
}

func (h *Controller) PutLogo(ctx context.Context, request api.PutLogoRequestObject) (api.PutLogoResponseObject, error) {
	caller, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNotLoggedIn
	}
	upload, err := readLogoUpload(request.Body)
	if err != nil {
		return h.putLogoError(ctx, err)
	}
	put := services.LogoPut{Image: upload.image, HasImage: upload.hasImage, Name: upload.name, Symbols: upload.symbols,
		ExpectSymbols: upload.expectSymbols}
	if upload.approve != nil {
		reviewedId, err := primitive.ObjectIDFromHex(*upload.approve)
		if err != nil {
			return h.putLogoError(ctx, services.ErrLogoInvalid)
		}
		put.ApproveId = &reviewedId
	}
	// One call: the service validates everything, then applies the rename,
	// symbol links, approval or image in a single transaction (all or
	// nothing).
	entry, err := h.logos.Put(ctx, caller, request.Symbol, put)
	if err != nil {
		return h.putLogoError(ctx, err)
	}
	return api.PutLogo200JSONResponse(logoEntryToAPI(entry)), nil
}

func logoCompanyToAPI(company domain.Company) api.LogoCompany {
	out := api.LogoCompany{Id: company.Id.Hex(), Name: company.Name, Symbols: company.Symbols,
		State: api.LogoState(company.Display()), DecidedAt: company.DecidedAt}
	if company.MediaId != nil {
		out.MediaId = new(company.MediaId.Hex())
	}
	if company.Pending != nil {
		out.Pending = &api.LogoPending{MediaId: company.Pending.MediaId.Hex(), SubmittedBy: company.Pending.SubmittedBy.Hex(),
			SubmittedAt: company.Pending.SubmittedAt}
	}
	return out
}

// listLogoTab answers GET /logos?state= with one Logos-page tab.
func (h *Controller) listLogoTab(ctx context.Context, caller *domain.User, display domain.LogoDisplay) (api.ListLogosResponseObject, error) {
	listing, err := h.logos.List(ctx, caller, display)
	if errors.Is(err, services.ErrLogoForbidden) {
		return api.ListLogos403JSONResponse{ForbiddenJSONResponse: forbiddenMsg(err.Error())}, nil
	}
	if err != nil {
		h.reqLog(ctx).Error("logo listing failed", zap.Error(err))
		return nil, err
	}
	companies := make([]api.LogoCompany, 0, len(listing.Companies))
	for _, company := range listing.Companies {
		companies = append(companies, logoCompanyToAPI(company))
	}
	newSymbols := make([]api.LogoNewSymbol, 0, len(listing.NewSymbols))
	for _, count := range listing.NewSymbols {
		newSymbols = append(newSymbols, api.LogoNewSymbol{Symbol: count.Symbol, Holders: count.Holders, Name: count.Name})
	}
	return api.ListLogos200JSONResponse{Body: api.LogoListResponse{Companies: &companies, NewSymbols: &newSymbols}}, nil
}

func (h *Controller) DeleteLogo(ctx context.Context, request api.DeleteLogoRequestObject) (api.DeleteLogoResponseObject, error) {
	caller, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNotLoggedIn
	}
	var expect *domain.LogoDisplay
	if request.Params.Expect != nil {
		expected := domain.LogoDisplay(*request.Params.Expect)
		expect = &expected
	}
	entry, err := h.logos.Delete(ctx, caller, request.Symbol, expect)
	switch {
	case errors.Is(err, services.ErrLogoForbidden):
		return api.DeleteLogo403JSONResponse{ForbiddenJSONResponse: forbiddenMsg(err.Error())}, nil
	case errors.Is(err, services.ErrLogoNotFound), errors.Is(err, services.ErrLogoNotPending):
		return api.DeleteLogo404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse{Error: new(err.Error())}}, nil
	case errors.Is(err, services.ErrLogoChanged):
		return api.DeleteLogo409JSONResponse{ConflictJSONResponse: api.ConflictJSONResponse{Error: new(err.Error())}}, nil
	case err != nil:
		h.reqLog(ctx).Error("logo delete failed", zap.Error(err))
		return nil, err
	}
	return api.DeleteLogo200JSONResponse(logoEntryToAPI(entry)), nil
}

// putLogoError maps LogoService errors to PUT /logos/{symbol} responses.
func (h *Controller) putLogoError(ctx context.Context, err error) (api.PutLogoResponseObject, error) {
	message := new(err.Error())
	if errors.Is(err, persistence.ErrDuplicate) {
		message = new("a symbol is already linked to another company")
	}
	switch {
	case errors.Is(err, services.ErrLogoInvalid):
		return api.PutLogo400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse{Error: message}}, nil
	case errors.Is(err, services.ErrLogoForbidden):
		return api.PutLogo403JSONResponse{ForbiddenJSONResponse: forbiddenMsg(err.Error())}, nil
	case errors.Is(err, services.ErrLogoAwaitingReview), errors.Is(err, services.ErrLogoStale),
		errors.Is(err, services.ErrLogoNotPending), errors.Is(err, services.ErrLogoChanged),
		errors.Is(err, persistence.ErrDuplicate):
		return api.PutLogo409JSONResponse{ConflictJSONResponse: api.ConflictJSONResponse{Error: message}}, nil
	case errors.Is(err, services.ErrLogoTooLarge):
		return api.PutLogo413JSONResponse{Error: message}, nil
	case errors.Is(err, services.ErrLogoUnsupported):
		return api.PutLogo415JSONResponse{Error: message}, nil
	}
	h.reqLog(ctx).Error("logo upload failed", zap.Error(err))
	return nil, err
}

func (h *Controller) GetMedia(ctx context.Context, request api.GetMediaRequestObject) (api.GetMediaResponseObject, error) {
	caller, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNotLoggedIn
	}
	notFound := api.GetMedia404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse{Error: new("media not found")}}
	mediaId, err := primitive.ObjectIDFromHex(request.Id)
	if err != nil {
		return notFound, nil
	}
	media, err := h.logos.Media(ctx, caller, mediaId)
	if errors.Is(err, services.ErrLogoNotFound) {
		return notFound, nil
	}
	if err != nil {
		h.reqLog(ctx).Error("media read failed", zap.Error(err))
		return nil, err
	}
	return api.GetMedia200ImagepngResponse{
		Body:          bytes.NewReader(media.Bytes),
		ContentLength: int64(len(media.Bytes)),
		Headers: api.GetMedia200ResponseHeaders{
			CacheControl: new(mediaCacheControl),
			ETag:         new(`"` + media.Hash + `"`),
		},
	}, nil
}
