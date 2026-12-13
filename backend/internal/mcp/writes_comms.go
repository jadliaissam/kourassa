package mcp

import (
	"context"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// The web app's routes the phase 2 tools of MCP-T06 run (communication,
// surveys, calendar).
const (
	rAnnouncementCreate = "POST /app/classes/{id}/announcements"
	rChatPost           = "POST /app/chat/channels/{id}/messages"
	rSurvey             = "GET /app/classes/{id}/surveys/{sid}"
	rSurveyCreate       = "POST /app/classes/{id}/surveys"
	rSurveyOpen         = "POST /app/classes/{id}/surveys/{sid}/open"
	rSurveyClose        = "POST /app/classes/{id}/surveys/{sid}/close"
	rSlotCreate         = "POST /app/classes/{id}/timetable/slots"
	rSlotUpdate         = "PUT /app/classes/{id}/timetable/slots/{slotId}"
	rGroups             = "GET /app/classes/{id}/groups"
	// dmPages bounds the direct-message threads read to find chat_reply's
	// channel (50 a page).
	dmPages = 20
)

var (
	surveyArg  = id("The survey's id (from surveys_list).")
	channelArg = id("The channel's id (from chat_threads_list: a class channel's id, or a direct-message thread's channel_id).")
)

func commsWrites() []*Tool {
	return []*Tool{
		confirmed(write("announcement_publish", "Publish an announcement",
			"Publish an announcement to a class's students (or one group's), now or at publish_at: they are notified, and e-mailed when the class and the student allow it. Always confirmed by the professor first.",
			input(Schema{"class_id": classArg, "title": titleArg("The announcement's title."),
				"body_md":    textArg("The text (Markdown, at most 20,000 characters).", 20000),
				"group_id":   id("Only this group's students (from groups_list; default: the whole class)."),
				"publish_at": localArg("Publish it then instead of now (in the future).")}, "class_id", "title", "body_md"),
			output(Schema{"announcement": object("The announcement (state published, or scheduled).")}, "announcement"),
			[]string{rClass, rOverview, rGroups, rAnnouncementCreate}, []string{rAnnouncementCreate}, Annotations{OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				body := map[string]any{"title": args["title"], "body_md": args["body_md"], "group_id": args["group_id"], "publish_at": argStr(args, "publish_at")}
				m, err := c.send(ctx, rAnnouncementCreate, class(args), body)
				if err != nil {
					return nil, "", err
				}
				msg := "Annonce publiée."
				if argStr(args, "publish_at") != "" {
					msg = "Annonce programmée pour le " + localFR(argStr(args, "publish_at")) + "."
				}
				return keep(m, "announcement"), msg, nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				title, ov, err := classPreview(ctx, c, argStr(args, "class_id"))
				if err != nil {
					return nil, err
				}
				to := "aux " + plural(countOf(ov, "students"), "étudiant", "étudiants") + " de la classe « " + title + " »"
				if g := argStr(args, "group_id"); g != "" {
					name, err := groupName(ctx, c, args, g)
					if err != nil {
						return nil, err
					}
					to = "aux étudiants du groupe « " + name + " » de la classe « " + title + " »"
				}
				when := "dès maintenant"
				if s := argStr(args, "publish_at"); s != "" {
					when = "le " + localFR(s)
				}
				head := "Publier " + when + " une annonce " + to + " ; ils seront notifiés (et par e-mail si la classe et l'étudiant l'acceptent)."
				return &Preview{Message: head + " Titre et texte : ceux des arguments de l'appel (" + plural(utf8.RuneCountInString(argStr(args, "body_md")), "caractère", "caractères") + ").",
					Form:    head + "\n\nTitre : " + argStr(args, "title") + "\n\n" + argStr(args, "body_md"),
					Details: map[string]any{"class_id": argStr(args, "class_id"), "group_id": orNil(args["group_id"]), "students": countOf(ov, "students")}}, nil
			}),
		confirmed(write("chat_reply", "Post a chat message",
			"Post a message in the professor's name in one of a class's chat channels or in a direct-message thread with a student, optionally as a reply to one of its messages. The students of the channel see it at once. Always confirmed by the professor first.",
			input(Schema{"class_id": classArg, "channel_id": channelArg,
				"body":     Schema{"type": "string", "minLength": 1, "maxLength": 2000, "description": "The message (at most 2,000 characters)."},
				"reply_to": id("The message it answers (an id from chat_thread_get, in this channel)."),
			}, "class_id", "channel_id", "body"),
			output(Schema{"message": object("The message posted.")}, "message"),
			[]string{rClass, rOverview, rChat, rDMs, rChatPost}, []string{rChatPost}, Annotations{OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				body := map[string]any{"client_id": "mcp-" + strings.ReplaceAll(uuid.NewString(), "-", ""), "body": args["body"]}
				if r := argStr(args, "reply_to"); r != "" {
					body["reply_to"] = r
				}
				m, err := c.send(ctx, rChatPost, map[string]string{"id": argStr(args, "channel_id")}, body)
				if err != nil {
					return nil, "", err
				}
				msg := untrustedFiles(untrusted(minimize(keep(m, "message")), untrustedChat)).(map[string]any)
				// The parent is not read here: its author is taken for a
				// student's (untrusted_author).
				replyAuthors([]any{msg["message"]})
				return msg, "Message envoyé.", nil
			}),
			chatPreview),
		write("survey_create", "Create a survey",
			"Create a survey (sondage) in a class as a draft, from a built-in form (template: course_evaluation, midterm_feedback, exit_ticket) or empty (its questions are then written in Kourassa before it opens). Students do not see it until survey_open.",
			input(Schema{"class_id": classArg,
				"template":    enum("A built-in form (default: an empty form).", "course_evaluation", "midterm_feedback", "exit_ticket"),
				"locale":      enum("The template's language (default fr).", "fr", "ar", "en"),
				"title":       titleArg("The title (default: the template's)."),
				"description": textArg("The introduction shown to students.", 10000),
				"anonymous":   boolean("Answers are anonymous."),
				"allow_edit":  boolean("Students may edit their answer while it is open."),
				"opens_at":    localArg("When it opens, once opened (default: at once)."),
				"closes_at":   localArg("When it closes."),
				"group_ids":   Schema{"type": "array", "maxItems": 50, "items": id("A group's id (from groups_list)."), "description": "Only these groups' students (default: the whole class)."}},
				"class_id"),
			output(Schema{"survey": object("The survey (a draft).")}, "survey"), []string{rSurveyCreate}, []string{rSurveyCreate}, Annotations{},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				body := pick(args, "template", "locale", "title", "description", "anonymous", "allow_edit", "opens_at", "closes_at", "group_ids")
				if _, ok := body["template"]; !ok && argStr(args, "title") == "" {
					return nil, "", toolErr("invalid_argument", "give a title or a template")
				}
				m, err := c.send(ctx, rSurveyCreate, class(args), body)
				if err != nil {
					return nil, "", err
				}
				return keep(m, "survey"), "Sondage créé en brouillon : les étudiants ne le voient pas avant son ouverture.", nil
			}),
		confirmed(write("survey_open", "Open a survey",
			"Open a survey to the class's students (or its groups'): they are told when it opens, now or at its opening date. Always confirmed by the professor first.",
			input(Schema{"class_id": classArg, "survey_id": surveyArg}, "class_id", "survey_id"),
			output(Schema{"survey": object("The survey.")}, "survey"),
			[]string{rClass, rOverview, rSurvey, rSurveyOpen}, []string{rSurveyOpen}, Annotations{IdempotentHint: true, OpenWorldHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.send(ctx, rSurveyOpen, ids2(args, "id", "class_id", "sid", "survey_id"), nil)
				if err != nil {
					return nil, "", err
				}
				return keep(m, "survey"), "Sondage ouvert.", nil
			}),
			func(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
				title, ov, err := classPreview(ctx, c, argStr(args, "class_id"))
				if err != nil {
					return nil, err
				}
				m, err := c.get(ctx, rSurvey, ids2(args, "id", "class_id", "sid", "survey_id"), nil)
				if err != nil {
					return nil, err
				}
				sv, _ := m["survey"].(map[string]any)
				who := "les " + plural(countOf(ov, "students"), "étudiant", "étudiants") + " de la classe « " + title + " »"
				if g := list(sv, "group_ids"); len(g) > 0 {
					who = "les étudiants de " + plural(len(g), "groupe", "groupes") + " de la classe « " + title + " »"
				}
				return &Preview{Message: "Ouvrir le sondage « " + argStr(sv, "title") + " » : " + who + " pourront y répondre et en seront informés.",
					Details: map[string]any{"class_id": argStr(args, "class_id"), "survey_id": argStr(args, "survey_id"), "status": sv["status"]}}, nil
			}),
		write("survey_close", "Close a survey",
			"Close an open survey now: students can no longer answer; the results stay.",
			input(Schema{"class_id": classArg, "survey_id": surveyArg}, "class_id", "survey_id"),
			output(Schema{"survey": object("The survey.")}, "survey"), []string{rSurveyClose}, []string{rSurveyClose}, Annotations{IdempotentHint: true},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.send(ctx, rSurveyClose, ids2(args, "id", "class_id", "sid", "survey_id"), nil)
				if err != nil {
					return nil, "", err
				}
				return keep(m, "survey"), "Sondage clôturé.", nil
			}),
		write("timetable_slot_set", "Add or change a timetable slot",
			"Add a weekly slot to a class's timetable (without slot_id: weekday and starts_local required), or change one (slot_id, from timetable_get; only the fields given change). Its planned attendance sessions of the next 14 days are created, or generated again after a change of schedule.",
			input(Schema{"class_id": classArg, "slot_id": id("The slot to change (from timetable_get); omit to add one."),
				"weekday":      integer("1 (Monday) to 7 (Sunday).", 1, 7),
				"starts_local": Schema{"type": "string", "pattern": `^\d{2}:\d{2}$`, "description": "Start, local time of the institution, HH:MM."},
				"minutes":      integer("Length in minutes (default: the class's session length).", 10, 480),
				"room":         textArg("The room.", 100),
				"group_id":     nullableID("Only this group (from groups_list), or null for the whole class."),
				"active_from":  Schema{"type": "string", "pattern": `^\d{4}-\d{2}-\d{2}$`, "description": "First day it applies, YYYY-MM-DD (default: today)."},
				"active_to":    Schema{"type": []any{"string", "null"}, "pattern": `^\d{4}-\d{2}-\d{2}$`, "description": "Last day it applies, YYYY-MM-DD, or null for none."}},
				"class_id"),
			output(Schema{"slot": object("The slot."), "created": Schema{"type": "integer", "description": "Planned sessions created."},
				"removed": Schema{"type": "integer", "description": "Planned sessions removed (a change)."}}, "slot"),
			[]string{rSlotCreate, rSlotUpdate}, []string{rSlotCreate, rSlotUpdate}, Annotations{},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				body := pick(args, "weekday", "starts_local", "minutes", "room", "group_id", "active_from", "active_to")
				if sid := argStr(args, "slot_id"); sid != "" {
					if len(body) == 0 {
						return nil, "", toolErr("invalid_argument", "give at least one field to change")
					}
					m, err := c.send(ctx, rSlotUpdate, ids2(args, "id", "class_id", "slotId", "slot_id"), body)
					if err != nil {
						return nil, "", err
					}
					return keep(m, "slot", "created", "removed"), "Créneau modifié.", nil
				}
				m, err := c.send(ctx, rSlotCreate, class(args), body)
				if err != nil {
					return nil, "", err
				}
				return keep(m, "slot", "created"), "Créneau ajouté à l'emploi du temps.", nil
			}),
		read("groups_list", "List a class's groups",
			"A class's groups (TD, TP and other groups the professor made), with their id for group_id arguments and their number of students.",
			input(Schema{"class_id": classArg}, "class_id"), output(Schema{"groups": objects("The groups (id, kind, name, members).")}, "groups"),
			[]string{rGroups},
			func(ctx context.Context, c *Call, args map[string]any) (any, string, error) {
				m, err := c.get(ctx, rGroups, class(args), nil)
				if err != nil {
					return nil, "", err
				}
				l := list(m, "groups")
				return map[string]any{"groups": l}, count(len(l), "group", "groups"), nil
			}),
	}
}

// groupName is the name of a group of the class (the professor names
// groups): invalid_argument when it is not one of the class's, as the
// routes answer.
func groupName(ctx context.Context, c *Call, args map[string]any, gid string) (string, error) {
	gs, err := c.get(ctx, rGroups, class(args), nil)
	if err != nil {
		return "", err
	}
	for _, g := range list(gs, "groups") {
		if gm, ok := g.(map[string]any); ok && gm["id"] == gid {
			return argStr(gm, "name"), nil
		}
	}
	return "", httpx.BadRequest("invalid_group", "group_id is not a group of this class")
}

// chatPreview finds the channel among the class's own (its channels, then
// the professor's direct-message threads with its students): not_found
// otherwise. The student's name of a direct-message thread is theirs: in
// the details (untrusted_name) and the professor's form only.
func chatPreview(ctx context.Context, c *Call, args map[string]any) (*Preview, error) {
	title, ov, err := classPreview(ctx, c, argStr(args, "class_id"))
	if err != nil {
		return nil, err
	}
	chid := argStr(args, "channel_id")
	body := argStr(args, "body")
	size := plural(utf8.RuneCountInString(body), "caractère", "caractères")
	details := map[string]any{"class_id": argStr(args, "class_id"), "channel_id": chid}
	ch, err := c.get(ctx, rChat, class(args), nil)
	if err != nil {
		return nil, err
	}
	chat, _ := ch["chat"].(map[string]any)
	for _, x := range list(chat, "channels") {
		if xm, ok := x.(map[string]any); ok && xm["id"] == chid && xm["member_id"] == nil {
			if xm["enabled"] == false {
				// The route refuses it while the class's switch is off.
				return nil, httpx.Forbidden("chat_disabled")
			}
			head := "Publier dans le canal de la classe « " + title + " » (" + plural(countOf(ov, "students"), "étudiant", "étudiants") + ") un message"
			details["kind"] = xm["kind"]
			return &Preview{Message: head + " de " + size + " (le texte de l'argument body).", Form: head + " :\n\n" + body, Details: details}, nil
		}
	}
	qs := url.Values{"limit": {"50"}}
	for range dmPages {
		dm, err := c.get(ctx, rDMs, class(args), qs)
		if err != nil {
			return nil, err
		}
		dms := list(dm, "dms")
		for _, x := range dms {
			if xm, ok := x.(map[string]any); ok && xm["channel_id"] == chid {
				if chat["dm_enabled"] == false {
					return nil, httpx.Forbidden("chat_disabled")
				}
				name := argStr(xm, "name")
				details["kind"], details["member_id"], details["untrusted_name"] = "dm", xm["member_id"], name
				return &Preview{Message: "Envoyer un message privé de " + size + " (le texte de l'argument body) à l'étudiant de la classe « " + title +
					" » nommé dans les détails (untrusted_name).",
					Form:    "Envoyer à l'étudiant « " + name + " » (classe « " + title + " ») ce message privé :\n\n" + body,
					Details: details}, nil
			}
		}
		more, _ := dm["more"].(bool)
		if !more || len(dms) == 0 {
			break
		}
		qs.Set("before", argStr(dms[len(dms)-1].(map[string]any), "last_message_id"))
	}
	return nil, httpx.NotFound("not_found")
}
