# PRD-020: Company Logos as Holding Thumbnails

* **Status**: Draft v1
* **Owner**: project owner
* **Design**: [DD-020](../designs/DD-020-company-logos.md)
* **Decision record**: [ADR-0005](../adrs/ADR-0005-media-in-mongo.md)
* **Rollout plan**: [PD-064](../plans/PD-064-company-logos.md)
* **Dependencies**: [PD-064 manifest](../feature-deps/PD-064-company-logos.md)
* **Visual spec**: [PD-064-company-logos.html](../visuals/PD-064-company-logos.html)

## 1. Problem

In UI_2.0, every holding is shown with a generic letter tile: up to four letters of the ticker on a colour derived from it (`JPL.NS` → `JPL`). The glass UI has no tile at all, just the script name. The tiles look alike, carry no brand recognition, and make a long holdings list slow to scan. Both UIs must behave the same. Any replacement must stay keyed on the **symbol**, never the user-typed script name, which differs between users for the same company (`JIOPLA`, `JIO`, `JIOPLATFORM`).

## 2. Goal

Show the company's logo in place of the letter tile, everywhere the tile appears, **at zero cost to users**: nobody is ever prompted to upload anything. Logos live in one central store shared by all users, looked up by the holding's **symbol** (never the script name), and curated by the super admin. A user *may* suggest a logo for a symbol the super admin hasn't decided on yet, but it is optional and never prompted. When there is no logo, the current letter tile shows; the feature can never make a screen worse than today.

## 3. Concepts

* **Company**: one entry in the central store, with one logo.
* **Symbol link**: a symbol that points to a company. A company has many symbols (NSE `JPL.NS`, BSE `JPL.BO` or a numeric BSE code, former tickers after a rename, optionally a US listing). A symbol belongs to **at most one** company.
* **Lookup**: holding symbol → company → logo. Matching is exact and case-insensitive on the symbol; there is no fuzzy matching on names.
* **Logo states** (per company):
  * **None**: no logo; letters show.
  * **Pending**: suggested by a user; shown only to that user until reviewed. Everyone else keeps seeing letters.
  * **Decided**: set, approved or removed by the super admin. Final; only the super admin changes it. Decided can hold a logo, or **no logo** (the super admin removed it): letters show and the company stays locked.

## 4. User stories

1. **As a user**, my holdings show each company's logo instead of letters, without me doing anything.
2. **As a user**, a holding with no known logo still shows the familiar letter tile.
3. **As a user**, the same company looks the same to me on every page, and the same as it does for every other user.
4. **As the super admin**, I open a separate logo-management view where I can add, edit and delete companies, their logos and their symbol links.
5. **As the super admin**, I see a **missing logos** list of symbols that users hold but that have no logo, so gaps don't go unnoticed.
6. **As the super admin**, a logo I set or remove stays that way: nothing automatic overrides my decision.
7. **As a user**, if a holding shows letters and the super admin hasn't decided on it yet, I can suggest a logo once. I see it right away; others see it after the super admin approves it.
8. **As a user**, if someone else's suggestion for that company is already awaiting review, I'm told so and can't submit another.
9. **As a user**, while my suggestion is awaiting review I can replace it with a better image or withdraw it.
10. **As the super admin**, I review pending suggestions in my logo view and approve, replace or reject each one.

## 5. Rules

1. **Central and shared.** One store for all users. Holdings keep only their symbol; no user data changes.
2. **Render everywhere, identically, in both UIs.** The holdings table and the Transactions page, in **UI_2.0 and glass**, show the logo when the store has one, and the letter tile otherwise. Glass gains the same tile (letters fallback included) so both UIs look and behave the same; this is a deliberate visual change to glass. The only per-viewer difference is a Pending logo, which its submitter sees and others don't. Display surfaces only render; logos are managed in exactly two places: the holding **Edit** dialog (users) and the **Logos** admin page (super admin).
3. **Uniform tile.** Logos sit in a uniform tile (same size, rounded, neutral background) so lists stay tidy in every theme.
4. **Coverage comes from the super admin and user suggestions.** Every symbol that users hold without a logo appears on the super admin's missing-logos list, which is their to-do queue. (Auto-fetch is deferred; see Later.)
5. **The super admin has final authority.**
   * A logo the super admin adds, edits or approves is never overwritten by users.
   * A logo the super admin removes is gone immediately (letters show) and is **never refilled by users**; only the super admin can add one back.
   * Adding or changing a logo takes effect on the next view for every user.
6. **No special cases.** ETFs, funds and stocks follow the same flow.
7. **One user suggestion per company, before the super admin decides.**
   * Allowed only while the company is None (including a symbol the store doesn't know yet). Optional and never prompted.
   * Made from the holding's **Edit** dialog (both shells share it), only when editing an existing holding of the user's own: not when adding a holding, and not in admin act-as.
   * The first suggestion wins: the company becomes Pending, and other users who try are told a logo is awaiting review.
   * Pending is visible only to its submitter until reviewed.
   * While Pending, the submitter (and only the submitter) may **replace** the image or **withdraw** the suggestion. Withdraw returns the company to None, open to anyone. "Once" means one open suggestion per company, not one attempt per user.
   * Review outcomes: **approve** (becomes Decided, shown to everyone), **replace** (the super admin's own logo becomes Decided), **reject** (back to None, open for one new suggestion from any user).
   * A Pending suggestion stays in the queue even if its submitter deletes the holding; it is still useful to everyone.
   * The super admin approves exactly the image they reviewed; a replacement uploaded during review is not approved by accident.
   * Users can't change or remove a Decided logo, or hide logos for themselves.

## 6. In scope

* Central logo store (companies, logos, symbol links)
* Logo rendering with letter-tile fallback on the holdings table and Transactions page, in UI_2.0 and glass (glass gains the tile)
* Super-admin **Logos** page (Administration → Logos) with **New / Pending / Decided / Removed** tabs: add / edit / delete companies, logos and symbol links; review suggestions
* Optional logo section in the holding **Edit** dialog: suggest, replace or withdraw while Pending; the "awaiting review" notice

## 7. Out of scope (non-goals)

* Multiple competing suggestions per company
* Users changing or hiding a Decided logo
* Logos for physical gold (no symbol)
* Logos on other surfaces (History, Dividends, ⌘K, dialogs other than Edit)
* Logo actions on display surfaces (tiles, details dialog)
* Automatic symbol-link discovery across exchanges (e.g. inferring `JPL.BO` from `JPL.NS`); links are added by the super admin
* Removing a logo because no user holds the symbol any more: logos belong to the company, so a Decided logo outlives every holding

## 8. Later

* **Auto-fetch**: find a logo on its own when a symbol is first held (e.g. the company website from Yahoo's profile, then the site's own icon or a logo API). Adds an **Auto** state that sits below Pending and Decided: users may suggest over it, and it never overwrites or refills a super-admin decision.

## 9. Design

Answered in [DD-020](../designs/DD-020-company-logos.md) and [ADR-0005](../adrs/ADR-0005-media-in-mongo.md).

## 10. Success criteria

* Zero prompts or extra steps for users; once a logo exists, every holding of that company shows it with no user action
* No UI_2.0 screen regresses: every holding without a logo looks exactly as it does today; glass shows the same letter tile as UI_2.0
* A logo added, edited or removed by the super admin shows up for all users on their next view
* User suggestions never overwrite or refill a super-admin decision (covered by a test)
* A Pending logo is visible to its submitter only; a second suggestion for the same company is refused with the "awaiting review" notice
* Rejecting or withdrawing a suggestion reopens the company; approving one that was replaced mid-review approves only the reviewed image
* `JPL.NS` and `JPL.BO` linked to one company render the same logo
