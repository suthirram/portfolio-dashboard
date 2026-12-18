package services

import (
	"errors"

	"go.mongodb.org/mongo-driver/bson/primitive"

	"portfolio-dashboard/internal/domain"
)

var (
	ErrLogoForbidden      = errors.New("logo: not allowed")
	ErrLogoInvalid        = errors.New("logo: invalid request")
	ErrLogoNotFound       = errors.New("logo: not found")
	ErrLogoAwaitingReview = errors.New("logo: a logo for this company is awaiting review")
	ErrLogoStale          = errors.New("logo: the suggestion changed since you reviewed it")
	ErrLogoNotPending     = errors.New("logo: nothing to review")
	ErrLogoChanged        = errors.New("logo: the company changed since you loaded it; reload and try again")
)

// symbolsChanged reports whether company's symbols differ from expected, the
// list the caller saw (order ignored). A missing company has none.
func symbolsChanged(company *domain.Company, expected []string) bool {
	var current []string
	if company != nil {
		current = company.Symbols
	}
	if len(current) != len(expected) {
		return true
	}
	seen := make(map[string]bool, len(current))
	for _, symbol := range current {
		seen[symbol] = true
	}
	for _, symbol := range expected {
		if !seen[symbol] {
			return true
		}
	}
	return false
}

// LogoAction is what a caller asks for on one symbol.
type LogoAction int

const (
	ActionUpload LogoAction = iota + 1
	ActionApprove
	ActionEditCompany
	ActionDelete
)

// LogoOp is the transition decideLogo allows.
type LogoOp int

const (
	OpSetDecided LogoOp = iota + 1 // the super admin's image becomes the live logo
	OpEditCompany
	OpApprove
	OpReject
	OpRemove
	OpDeleteCompany
	OpSuggest
	OpWithdraw
)

// LogoRequest is one request against a symbol's company.
type LogoRequest struct {
	Action    LogoAction
	ApproveId primitive.ObjectID // ActionApprove: the image the super admin reviewed
}

// decideLogo returns the transition for (caller, company, request), or a
// typed error the controller maps to 400 / 403 / 404 / 409 (DD-020 §2).
// company is nil when the symbol is unknown.
//
// Super admin: uploads decide, edits apply, approve pins the reviewed image,
// and DELETE steps down one level (Pending → reject, Decided → Removed,
// Removed or None → company deleted). Users and region admins: one
// suggestion while undecided (New), replaced or withdrawn only by its
// submitter; someone else's suggestion is "awaiting review"; a super-admin
// decision is final.
func decideLogo(caller *domain.User, company *domain.Company, request LogoRequest) (LogoOp, error) {
	display := company.Display()
	if caller.IsSuperAdmin() {
		switch request.Action {
		case ActionUpload:
			return OpSetDecided, nil
		case ActionEditCompany:
			return OpEditCompany, nil
		case ActionApprove:
			if display != domain.DisplayPending {
				return 0, ErrLogoNotPending
			}
			if company.Pending.MediaId != request.ApproveId {
				return 0, ErrLogoStale
			}
			return OpApprove, nil
		case ActionDelete:
			switch {
			case company == nil:
				return 0, ErrLogoNotFound
			case display == domain.DisplayPending:
				return OpReject, nil
			case display == domain.DisplayDecided:
				return OpRemove, nil
			}
			return OpDeleteCompany, nil
		}
		return 0, ErrLogoInvalid
	}
	ownPending := display == domain.DisplayPending && company.Pending.SubmittedBy == caller.ID
	switch request.Action {
	case ActionUpload:
		switch {
		case display == domain.DisplayNew, ownPending:
			return OpSuggest, nil
		case display == domain.DisplayPending:
			return 0, ErrLogoAwaitingReview
		}
	case ActionDelete:
		if ownPending {
			return OpWithdraw, nil
		}
		if company == nil {
			return 0, ErrLogoNotFound
		}
	}
	return 0, ErrLogoForbidden
}

// LogoEntry is one symbol's logo as a viewer may see it (DD-020 §3.1).
type LogoEntry struct {
	Display domain.LogoDisplay
	MediaId *primitive.ObjectID // set only when the viewer may see the image
	Mine    bool                // the pending suggestion is the viewer's own
}

// entryFor is viewerId's view of company: Decided shows its logo, a Pending
// suggestion shows only to its submitter, Removed shows letters.
func entryFor(company *domain.Company, viewerId primitive.ObjectID) LogoEntry {
	entry := LogoEntry{Display: company.Display()}
	switch entry.Display {
	case domain.DisplayDecided:
		entry.MediaId = company.MediaId
	case domain.DisplayPending:
		entry.Mine = company.Pending.SubmittedBy == viewerId
		if entry.Mine {
			pendingId := company.Pending.MediaId
			entry.MediaId = &pendingId
		}
	}
	return entry
}

// mediaVisible reports whether viewer may load mediaId given the companies
// referencing it: a live logo is visible to everyone, a pending one only to
// its submitter and the super admin, an unreferenced one to nobody.
func mediaVisible(companies []domain.Company, mediaId primitive.ObjectID, viewer *domain.User) bool {
	for _, company := range companies {
		if company.MediaId != nil && *company.MediaId == mediaId {
			return true
		}
		if company.Pending != nil && company.Pending.MediaId == mediaId &&
			(viewer.IsSuperAdmin() || company.Pending.SubmittedBy == viewer.ID) {
			return true
		}
	}
	return false
}
