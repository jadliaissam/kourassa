package httpx

import (
	"encoding/base64"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// LocaleCookie is the web's language cookie (docs/specs/i18n.md): same
// origin as /app, so every API request and socket upgrade carries it.
const LocaleCookie = "kourassa-locale"

func knownLocale(s string) bool { return s == "fr" || s == "ar" }

// RequestLocale is the language a request shows names in
// (docs/plans/NAMES.md decision 5): the route's own lang parameter (the
// exports), else the kourassa-locale cookie, else account (the signed-in
// account's accounts.locale, "" when none), else Accept-Language, else fr.
// An unknown value at any step falls through to the next.
func RequestLocale(r *http.Request, account string) string {
	if l := r.URL.Query().Get("lang"); knownLocale(l) {
		return l
	}
	if c, err := r.Cookie(LocaleCookie); err == nil && knownLocale(c.Value) {
		return c.Value
	}
	if knownLocale(account) {
		return account
	}
	if l := acceptLanguage(r.Header.Get("Accept-Language")); l != "" {
		return l
	}
	return "fr"
}

// acceptLanguage is the first of fr and ar by the header's weights (ties in
// header order), "" when it names neither. ar-MA counts as ar.
func acceptLanguage(h string) string {
	type tag struct {
		lang string
		q    float64
	}
	var tags []tag
	for _, part := range strings.Split(h, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		primary, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(name)), "-")
		if !knownLocale(primary) {
			continue
		}
		q := 1.0
		for _, p := range strings.Split(params, ";") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(p), "q="); ok {
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					q = f
				}
			}
		}
		if q > 0 {
			tags = append(tags, tag{primary, q})
		}
	}
	sort.SliceStable(tags, func(i, j int) bool { return tags[i].q > tags[j].q })
	if len(tags) == 0 {
		return ""
	}
	return tags[0].lang
}

// NameCursor is a keyset cursor on (shown name, id) for a list sorted by
// lower(app_name(..)), id: sortName is Postgres's lower() of the shown name
// (Go's ToLower can differ). It carries the locale the name was shown in,
// since the order differs between languages.
func NameCursor(locale string, id uuid.UUID, sortName string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(locale + ":" + id.String() + sortName))
}

// ParseNameCursor reads a NameCursor for a request shown in locale: 400
// bad_cursor when it is malformed or was made in another locale.
func ParseNameCursor(c, locale string) (*uuid.UUID, *string, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil || len(b) < 3+36 || string(b[:3]) != locale+":" {
		return nil, nil, BadRequest("bad_cursor", "invalid cursor")
	}
	id, err := uuid.Parse(string(b[3 : 3+36]))
	if err != nil {
		return nil, nil, BadRequest("bad_cursor", "invalid cursor")
	}
	name := string(b[3+36:])
	return &id, &name, nil
}
