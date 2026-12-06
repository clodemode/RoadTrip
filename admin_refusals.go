package main

import (
	"errors"
	"fmt"
)

// The signed-in admin pages (the post form, the lodging form and a post's
// edit page) redirect with a short code in ?error= and print the fixed
// sentence the code names, the way /plan does with planRefusals. A code the
// table does not hold prints nothing, so a crafted link cannot put a sentence
// the app never wrote on a page that looks like the app speaking.
const (
	adminErrForm         = "form"
	adminErrTooLarge     = "too_large"
	adminErrNoLeg        = "no_leg"
	adminErrNoKind       = "no_kind"
	adminErrEmpty        = "empty"
	adminErrEditEmpty    = "edit_empty"
	adminErrTime         = "time"
	adminErrPhotoNotJPEG = "photo_not_jpeg"
	adminErrPhotoPixels  = "photo_pixels"
	adminErrPhotoRead    = "photo_read"
	adminErrOverlay      = "overlay"
	adminErrSave         = "save"
	adminErrPin          = "pin"
	adminErrAfterOpen    = "after_open"
	adminErrAfterStart   = "after_start"
	adminErrAfterCheckin = "after_checkin"
)

var adminRefusals = map[string]string{
	adminErrForm:      "Could not read the form.",
	adminErrTooLarge:  fmt.Sprintf("That upload is over the %d MB limit.", maxUploadBytes>>20),
	adminErrNoLeg:     "Pick a leg.",
	adminErrNoKind:    "Pick a kind.",
	adminErrEmpty:     "Say something, or attach a photo.",
	adminErrEditEmpty: "Say something — a post with no photo needs a title or a body.",
	adminErrTime:      "Could not read the time; use the picker.",
	adminErrPhotoNotJPEG: "Only JPEG photos are accepted — HEIC is not supported. " +
		"On iPhone set Settings → Camera → Formats → Most Compatible, or share the photo as JPEG.",
	adminErrPhotoPixels: fmt.Sprintf("That photo is over the %d MP limit. "+
		"The phone's HEIF→JPEG export at Most Compatible is fine, or share a smaller copy.", maxMegapixels),
	adminErrPhotoRead:    "Could not read the photo. Try it again, or share it as a JPEG.",
	adminErrOverlay:      "Could not read the overlay that is on the volume, so nothing was saved.",
	adminErrSave:         "Could not save; nothing was changed. Try again.",
	adminErrPin:          "Saved, but the pin did not move.",
	adminErrAfterOpen:    "The post is saved, but the trip could not be opened.",
	adminErrAfterStart:   "The post is saved, but the drive could not be started.",
	adminErrAfterCheckin: "The post is saved, but the check-in failed.",
}

// photoRefusal is a photo savePhoto refuses for a reason the phone can act
// on, with the admin code that names it.
type photoRefusal struct{ code, msg string }

func (e *photoRefusal) Error() string { return e.msg }

// photoRefusalCode is the admin code for a photo savePhoto would not keep.
func photoRefusalCode(err error) string {
	var pr *photoRefusal
	switch {
	case errors.Is(err, ErrNotJPEG):
		return adminErrPhotoNotJPEG
	case errors.As(err, &pr):
		return pr.code
	}
	return adminErrPhotoRead
}
