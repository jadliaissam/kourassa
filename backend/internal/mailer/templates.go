package mailer

import (
	"bytes"
	"embed"
	"fmt"
	htmltemplate "html/template"
	"io/fs"
	"slices"
	"strings"
	"sync"
	texttemplate "text/template"
)

// Templates live in templates/<name>/ as <locale>.subject.tmpl, <locale>.txt.tmpl
// and <locale>.html.tmpl for every locale, wrapped by templates/layout.*.tmpl.
// TestEveryTemplateExistsInEveryLocale fails when a locale is missing.
//
//go:embed templates
var templateFS embed.FS

// Locales are the languages emails are written in; the first is the fallback.
var Locales = []string{"fr", "ar"}

// DefaultLocale is used for a recipient whose locale is unknown.
const DefaultLocale = "fr"

// Brand is the product name in the layout header.
const Brand = "Kourassa"

// NormalizeLocale maps a locale tag such as "ar", "ar-MA" or "fr_FR" to one of
// Locales, falling back to DefaultLocale.
func NormalizeLocale(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.IndexAny(s, "-_"); i >= 0 {
		s = s[:i]
	}
	if slices.Contains(Locales, s) {
		return s
	}
	return DefaultLocale
}

// view is what templates see.
type view struct {
	Lang  string // "fr" or "ar"
	Dir   string // "ltr" or "rtl"
	Align string // "left" or "right", the text-align that goes with Dir
	Brand string
	Data  map[string]string // caller values; HTML-escaped in the HTML part
}

func newView(locale string, data map[string]string) view {
	v := view{Lang: locale, Dir: "ltr", Align: "left", Brand: Brand, Data: data}
	if locale == "ar" {
		v.Dir, v.Align = "rtl", "right"
	}
	return v
}

// Rendered is a template in one locale, ready to send.
type Rendered struct {
	Subject string // one line
	Text    string
	HTML    string
}

type compiled struct {
	subject *texttemplate.Template
	text    *texttemplate.Template
	html    *htmltemplate.Template
}

var (
	compileOnce sync.Once
	compileErr  error
	byName      map[string]map[string]*compiled // name -> locale -> templates
)

func compileAll() {
	byName = map[string]map[string]*compiled{}
	entries, err := fs.ReadDir(templateFS, "templates")
	if err != nil {
		compileErr = err
		return
	}
	read := func(path string) string {
		b, err := fs.ReadFile(templateFS, path)
		if err != nil && compileErr == nil {
			compileErr = err
		}
		return string(b)
	}
	layoutText, layoutHTML := read("templates/layout.txt.tmpl"), read("templates/layout.html.tmpl")
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		byName[name] = map[string]*compiled{}
		for _, loc := range Locales {
			dir := "templates/" + name + "/" + loc
			c := &compiled{}
			var err error
			if c.subject, err = texttemplate.New("subject").Parse(read(dir + ".subject.tmpl")); err == nil {
				if c.text, err = texttemplate.New("layout").Parse(layoutText); err == nil {
					_, err = c.text.Parse(read(dir + ".txt.tmpl"))
				}
			}
			if err == nil {
				if c.html, err = htmltemplate.New("layout").Parse(layoutHTML); err == nil {
					_, err = c.html.Parse(read(dir + ".html.tmpl"))
				}
			}
			if err != nil && compileErr == nil {
				compileErr = fmt.Errorf("mailer: template %s/%s: %w", name, loc, err)
			}
			byName[name][loc] = c
		}
	}
}

// Names lists the available templates.
func Names() []string {
	compileOnce.Do(compileAll)
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// RequiredData lists the Data keys each template prints. Enqueue refuses a
// job that lacks one, so a missing value fails in the caller instead of
// reaching a recipient as "<no value>"; the template test renders each
// template with exactly these keys.
var RequiredData = map[string][]string{
	"test":                {},
	"invite":              {"org", "url", "expires"},
	"password_reset":      {"url", "minutes"},
	"verify_email":        {"code", "url", "minutes"},
	"join_approved":       {"class", "professor", "url"},
	"institutional_email": {"code", "minutes"},
	"join_rejected":       {"class", "professor", "url"},
	// A student of an imported official list, to join the class (UX4-T03s).
	"roster_invite": {"class", "professor", "url", "code"},
	// No grade in it (Round 40): the class, its teacher and the link.
	"grades_published": {"class", "professor", "url"},
	// The owner of an archived class, 30 days before its purge (M3-T19c).
	"class_purge_notice": {"class", "date", "url"},
	// note is optional (the professor's decision note).
	"justification_approved":     {"class", "professor", "url"},
	"justification_rejected":     {"class", "professor", "url"},
	"feedback":                   {"org", "author", "author_email", "page", "app_sha", "body", "screenshot", "url"},
	"account_deletion_requested": {"org", "date", "url"},
	// A deletion the platform admin scheduled or cancelled (DR-T01s): the
	// institution did it; never a reason.
	"account_deletion_scheduled": {"org", "date"},
	// date is optional: set when the admin withdrew a takeover and her own
	// deletion stays set for that date.
	"account_deletion_cancelled": {"org", "url"},
	"contact":                    {"name", "email", "role", "message"},
	// A notification's email (M7-T01d1): kind picks the sentence; item (a
	// quiz, lab, section or assignment title) is printed by the kinds that
	// have one and is empty for the others.
	"notification": {"kind", "class", "url"},
}

// HasTemplate reports whether name exists.
func HasTemplate(name string) bool {
	compileOnce.Do(compileAll)
	_, ok := byName[name]
	return ok
}

// Render renders template name in locale (normalized, so an unknown locale
// becomes DefaultLocale). data values are HTML-escaped in the HTML part and
// inserted as they are in the text part; the subject has line breaks replaced
// by spaces so a value can never end the Subject header.
func Render(name, locale string, data map[string]string) (Rendered, error) {
	compileOnce.Do(compileAll)
	if compileErr != nil {
		return Rendered{}, compileErr
	}
	locale = NormalizeLocale(locale)
	c := byName[name][locale]
	if c == nil {
		return Rendered{}, fmt.Errorf("mailer: unknown template %q", name)
	}
	v := newView(locale, data)
	var subject, text, html bytes.Buffer
	if err := c.subject.Execute(&subject, v); err != nil {
		return Rendered{}, fmt.Errorf("mailer: template %s/%s subject: %w", name, locale, err)
	}
	if err := c.text.ExecuteTemplate(&text, "layout", v); err != nil {
		return Rendered{}, fmt.Errorf("mailer: template %s/%s text: %w", name, locale, err)
	}
	if err := c.html.ExecuteTemplate(&html, "layout", v); err != nil {
		return Rendered{}, fmt.Errorf("mailer: template %s/%s html: %w", name, locale, err)
	}
	return Rendered{Subject: oneLine(subject.String()), Text: text.String(), HTML: html.String()}, nil
}

// oneLine collapses every run of whitespace and control characters to one space.
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return r < ' ' || r == 0x7f || r == 0x85 || r == 0x2028 || r == 0x2029 || r == ' '
	}), " ")
}
