package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

// sendTestTimeout bounds a direct send.
const sendTestTimeout = time.Minute

// runSendTestEmail is `kourassa send-test-email --to <addr> [--locale fr|ar]
// [--queue]`, for the owner to check delivery from the deployed app (run it
// inside the container; docs/ops/email.md). By default it sends through the
// configured mailer right away and reports the SMTP error, if any. With
// --queue it enqueues a send_email job instead, which the running server's
// worker delivers: that also proves the queue. With MAILER=log nothing is
// delivered, and it says so.
func runSendTestEmail(ctx context.Context, args []string, out io.Writer) error {
	fl := flag.NewFlagSet("send-test-email", flag.ContinueOnError)
	to := fl.String("to", "", "recipient address (required)")
	locale := fl.String("locale", "fr", "language of the email: fr or ar")
	queue := fl.Bool("queue", false, "enqueue a send_email job for the server's worker instead of sending now")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if fl.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fl.Arg(0))
	}
	if _, err := mailer.ParseRecipient(*to); err != nil {
		return fmt.Errorf("--to: %w", err)
	}
	if !slices.Contains(mailer.Locales, *locale) {
		return fmt.Errorf("--locale must be one of %v", mailer.Locales)
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	logOnly := cfg.Mailer == config.MailerLog
	p := mailer.Payload{Template: "test", To: *to, Locale: *locale}

	if *queue {
		owner, err := startup(ctx, cfg)
		if err != nil {
			return err
		}
		pool, err := requestPool(ctx, cfg, owner)
		owner.Close()
		if err != nil {
			return err
		}
		defer pool.Close()
		var id string
		err = db.InTx(ctx, pool, db.Scope{}, func(tx pgx.Tx) error {
			jid, err := mailer.Enqueue(ctx, tx, p)
			id = jid.String()
			return err
		})
		if err != nil {
			return err
		}
		if logOnly {
			fmt.Fprintf(out, "queued job %s. MAILER=log: the running server's worker only logs it (recipient domain, template, locale) and nothing is delivered. Set MAILER=smtp and SMTP_* to test delivery.\n", id)
			return nil
		}
		fmt.Fprintf(out, "queued job %s; the running server's worker sends it within a few seconds (a failure shows in its log and, after retries, as a dead job: docs/ops/email.md)\n", id)
		return nil
	}

	m, err := mailer.New(cfg)
	if err != nil {
		return err
	}
	r, err := mailer.Render(p.Template, p.Locale, nil)
	if err != nil {
		return err
	}
	sctx, cancel := context.WithTimeout(ctx, sendTestTimeout)
	defer cancel()
	err = m.Send(sctx, mailer.Message{To: p.To, Subject: r.Subject, Text: r.Text, HTML: r.HTML, Template: p.Template, Locale: p.Locale})
	if err != nil {
		return fmt.Errorf("send failed: %w", err)
	}
	if logOnly {
		fmt.Fprintln(out, "MAILER=log: nothing was delivered; the log line shows the recipient's domain, template and locale only. Set MAILER=smtp and SMTP_* to test delivery.")
		return nil
	}
	fmt.Fprintf(out, "accepted by the SMTP server, %s version; check the mailbox and its spam folder\n", *locale)
	return nil
}
