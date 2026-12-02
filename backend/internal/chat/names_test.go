package chat_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
)

// A channel's messages name their senders in the viewer's language
// (docs/plans/NAMES.md decision 5): the Arabic name or the Latin fallback,
// for the sender and for a reply's parent (both read through outer joins).
// Messages keep their time order, so there is no name order to check.
func TestMessageNamesByLocale(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	authztest.SetArabicName(t, f.owner, c.amal, "أمل")
	var latin struct{ amal, badr string }
	if err := f.owner.QueryRow(t.Context(), `SELECT (SELECT display_name FROM accounts WHERE id = $1), (SELECT display_name FROM accounts WHERE id = $2)`, c.amal, c.badr).Scan(&latin.amal, &latin.badr); err != nil {
		t.Fatal(err)
	}
	first := msgOf(t, f.post(c.channel, "names-1", "Bonjour", c.amalC))
	if rec := f.reply(c.channel, "names-2", "Salut", first.ID, c.badrC); rec.Code != http.StatusCreated {
		t.Fatalf("reply: %d %s", rec.Code, rec.Body)
	}
	for _, x := range []struct{ locale, amal string }{{"fr", latin.amal}, {"ar", "أمل"}} {
		p := pageOf(t, authztest.RequestIn(f.h, x.locale, "GET", msgsPath(c.channel), "", f.w.ProfA))
		if len(p.Messages) != 2 {
			t.Fatalf("%s: %+v", x.locale, p.Messages)
		}
		m1, m2 := p.Messages[0], p.Messages[1] // newest first: put the parent first
		if m1.ReplyTo != nil {
			m1, m2 = m2, m1
		}
		if m1.Sender == nil || m1.Sender.Name != x.amal || m2.Sender == nil || m2.Sender.Name != latin.badr {
			t.Errorf("%s senders: %+v %+v", x.locale, m1.Sender, m2.Sender)
		}
		if m2.ReplyTo == nil || m2.ReplyTo.Author == nil || *m2.ReplyTo.Author != x.amal {
			t.Errorf("%s reply author: %+v", x.locale, m2.ReplyTo)
		}
	}
	// The send answer goes to its sender only: her name and the reply's
	// author in her language (N-T04s).
	for i, x := range []struct{ locale, amal string }{{"fr", latin.amal}, {"ar", "أمل"}} {
		body, _ := json.Marshal(map[string]any{"client_id": fmt.Sprintf("names-own-%d", i), "body": "Re", "reply_to": first.ID})
		m := msgOf(t, authztest.RequestIn(f.h, x.locale, "POST", msgsPath(c.channel), string(body), c.amalC))
		if m.Sender == nil || m.Sender.Name != x.amal || m.ReplyTo == nil || m.ReplyTo.Author == nil || *m.ReplyTo.Author != x.amal {
			t.Errorf("%s send answer: %+v %+v", x.locale, m.Sender, m.ReplyTo)
		}
	}
}
