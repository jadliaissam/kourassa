// Command seed fills a LOCAL database with a realistic pilot (owner's local
// workflow, PLAN Round 102): a platform admin, two institutions with their
// academic year, two professors, courses with a syllabus and an outline,
// classes with groups, ~50 students (some pending), past sessions with
// mixed attendance, justifications, participation marks, and one session
// open now. It writes as the database owner, like the migrations.
//
//	make seed-ux   adds the demo data of the UX mockups (UX0-T03; see docs/ui-redesign/README.md)
//	make seed   (or: cd backend && go run ./cmd/seed -db postgres://kourassa:kourassa@localhost:5432/kourassa?sslmode=disable [-reset])
//
// -reset drops every table first (local hosts only). Without it, a seeded
// database is left alone. Every account's password is in the output.
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/big"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
)

const (
	adminEmail    = "admin@kourassa.local"
	profPassword  = "kourassa-local"
	studentPwd    = "etudiant-local"
	marker        = "uh2-fsbm" // the first org's slug: present means seeded
	joinAlphabet  = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	sessionLength = 2 * time.Hour
)

var firstNames = []string{"Amina", "Youssef", "Salma", "Mehdi", "Khadija", "Omar", "Imane", "Hamza", "Sara", "Ayoub", "Hiba", "Anas",
	"Fatima Zahra", "Zakaria", "Meryem", "Soufiane", "Nour", "Ilyas", "Chaimae", "Reda", "Asmae", "Bilal", "Ghita", "Othmane", "Hajar",
	"Achraf", "Douae", "Ismail", "Rania", "Walid", "Kawtar", "Adam", "Yasmine", "Taha", "Oumaima", "Nabil", "Siham", "Karim", "Houda", "Mouad",
	"Lina", "Aymane", "Basma", "Saad", "Nisrine", "Hicham", "Malak", "Driss", "Wiam", "Tarik"}
var lastNames = []string{"Benali", "El Amrani", "Idrissi", "Alaoui", "Bennani", "Chraibi", "Tazi", "Berrada", "El Fassi", "Ouazzani",
	"Lahlou", "Kettani", "Sefrioui", "Bouzidi", "Ait Ahmed", "Naciri", "El Khattabi", "Zniber", "Benjelloun", "Mansouri"}

// The Arabic-script forms of the names above (docs/plans/NAMES.md): two
// students in three get an Arabic name, the third keeps the Latin one only.
var firstNamesAr = []string{"أمينة", "يوسف", "سلمى", "مهدي", "خديجة", "عمر", "إيمان", "حمزة", "سارة", "أيوب", "هبة", "أنس",
	"فاطمة الزهراء", "زكرياء", "مريم", "سفيان", "نور", "إلياس", "شيماء", "رضا", "أسماء", "بلال", "غيتة", "عثمان", "هاجر",
	"أشرف", "دعاء", "إسماعيل", "رانية", "وليد", "كوثر", "آدم", "ياسمين", "طه", "أميمة", "نبيل", "سهام", "كريم", "هدى", "معاذ",
	"لينا", "أيمن", "بسمة", "سعد", "نسرين", "هشام", "ملاك", "إدريس", "وئام", "طارق"}
var lastNamesAr = []string{"بنعلي", "العمراني", "الإدريسي", "العلوي", "بناني", "الشرايبي", "التازي", "برادة", "الفاسي", "الوزاني",
	"لحلو", "الكتاني", "الصفريوي", "البوزيدي", "آيت أحمد", "الناصري", "الخطابي", "زنيبر", "بنجلون", "المنصوري"}

// Nadia has an Arabic name, Omar keeps the Latin one only (both cases show).
const seedProfNadiaAr = "نادية بنعلي"

func main() {
	reset := flag.Bool("reset", false, "drop every table first (local databases only)")
	ux := flag.Bool("ux", false, "also add the UX demo data drawn in docs/ui-redesign/mockups (make seed-ux)")
	dsnFlag := flag.String("db", "", "the local database URL (make seed passes it)")
	flag.Parse()
	dsn := *dsnFlag
	if dsn == "" {
		log.Fatal("seed: pass -db with the local database URL (or run make seed)")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") {
		log.Fatal("seed: refusing a database that is not on localhost")
	}
	ctx := context.Background()
	if *reset {
		conn, err := pgx.Connect(ctx, dsn)
		if err != nil {
			log.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public; GRANT USAGE ON SCHEMA public TO PUBLIC`); err != nil {
			log.Fatal(err)
		}
		_ = conn.Close(ctx)
		fmt.Println("seed: database emptied")
	}
	if _, err := db.Migrate(ctx, dsn, time.Minute); err != nil {
		log.Fatal("seed: migrate: ", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	exists := func(slug string) bool {
		var found bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orgs WHERE slug = $1)`, slug).Scan(&found); err != nil {
			log.Fatal(err)
		}
		return found
	}
	// Each part runs in its own transaction: the base pilot, then (with -ux)
	// the mockups' demo organisation, which needs the base professor.
	apply := func(name string, run func(*seeder) error) {
		s := &seeder{ctx: ctx, hasher: auth.NewHasher(2)}
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatal(err)
		}
		s.tx = tx
		if err := run(s); err != nil {
			_ = tx.Rollback(ctx)
			log.Fatal("seed: ", err)
		}
		if err := tx.Commit(ctx); err != nil {
			log.Fatal(err)
		}
		fmt.Println("seed: " + name + " done")
	}
	if exists(marker) {
		fmt.Println("seed: already seeded (run with -reset to start over)")
	} else {
		apply("pilot", (*seeder).run)
	}
	if *ux {
		if exists(uxMarker) {
			fmt.Println("seed: UX demo data already present (run make seed-ux-reset to start over)")
		} else {
			apply("UX demo data", (*seeder).runUX)
		}
	}
	printLogins()
	if *ux {
		fmt.Println(`UX demo: organisation "Université Hassan II — FS", professor nadia@kourassa.local; students ux.etudiant1…48@kourassa.local (L3), ux.gi2.1…38@kourassa.local (GI2)`)
	}
}

func printLogins() {
	fmt.Printf(`
Local logins (http://localhost:5173):
  admin      %s / %s
  professor  nadia@kourassa.local / %s   (both institutions)
  professor  omar@kourassa.local / %s    (UH2 only)
  students   etudiant1@kourassa.local … etudiant40@kourassa.local / %s (UH2)
             ensias1@kourassa.local … ensias12@kourassa.local / %s (ENSIAS)
`, adminEmail, profPassword, profPassword, profPassword, studentPwd, studentPwd)
}

type seeder struct {
	ctx    context.Context
	tx     pgx.Tx
	hasher *auth.Hasher
	hashes map[string]string
	n      int // students created, for names
}

func (s *seeder) exec(q string, args ...any) {
	if _, err := s.tx.Exec(s.ctx, q, args...); err != nil {
		panic(fmt.Errorf("%w\n%s", err, q))
	}
}

func (s *seeder) hash(pw string) string {
	if s.hashes == nil {
		s.hashes = map[string]string{}
	}
	if h, ok := s.hashes[pw]; ok {
		return h
	}
	h, err := s.hasher.Hash(s.ctx, pw)
	if err != nil {
		panic(err)
	}
	s.hashes[pw] = h
	return h
}

func pick(n int) int {
	v, _ := rand.Int(rand.Reader, big.NewInt(int64(n)))
	return int(v.Int64())
}

func joinCode() string {
	var b strings.Builder
	for range 8 {
		b.WriteByte(joinAlphabet[pick(len(joinAlphabet))])
	}
	return b.String()
}

func secret() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
}

func (s *seeder) run() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	now := time.Now()
	admin := uuid.New()
	s.exec(`INSERT INTO accounts (id, kind, email, email_verified_at, password_hash, display_name) VALUES ($1, 'platform_admin', $2, now(), $3, 'Admin local')`,
		admin, adminEmail, s.hash(profPassword))

	uh2, ensias := uuid.New(), uuid.New()
	s.exec(`INSERT INTO orgs (id, name, slug) VALUES ($1, 'Université Hassan II — FS Ben M''Sik', $2), ($3, 'Université Mohammed V — ENSIAS', 'um5-ensias')`, uh2, marker, ensias)
	semesters := map[uuid.UUID]uuid.UUID{}
	for _, org := range []uuid.UUID{uh2, ensias} {
		year, s1, s2 := uuid.New(), uuid.New(), uuid.New()
		s.exec(`INSERT INTO academic_years (id, org_id, label, starts_on, ends_on) VALUES ($1, $2, '2026-2027', '2026-09-01', '2027-08-31')`, year, org)
		s.exec(`INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) VALUES ($1, $2, $3, 'S1', '2026-09-01', '2027-01-31'), ($4, $2, $3, 'S2', '2027-02-01', '2027-06-30')`,
			s1, org, year, s2)
		semesters[org] = s1
	}

	prof := func(email, name, nameAr string, orgs ...uuid.UUID) uuid.UUID {
		id := uuid.New()
		var ar *string
		if nameAr != "" {
			ar = &nameAr
		}
		s.exec(`INSERT INTO accounts (id, kind, email, email_verified_at, password_hash, display_name, display_name_ar, last_seen_at) VALUES ($1, 'professor', $2, now(), $3, $4, $5, now())`,
			id, email, s.hash(profPassword), name, ar)
		for _, o := range orgs {
			s.exec(`INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, o, id)
		}
		return id
	}
	nadia := prof("nadia@kourassa.local", "Nadia Benali", seedProfNadiaAr, uh2, ensias)
	omar := prof("omar@kourassa.local", "Omar Idrissi", "", uh2)

	course := func(owner uuid.UUID, title, description, syllabus string, outline [][]string) uuid.UUID {
		id := uuid.New()
		s.exec(`INSERT INTO courses (id, owner_id, title, description, language, syllabus_md) VALUES ($1, $2, $3, $4, 'fr', $5)`, id, owner, title, description, syllabus)
		for i, sec := range outline {
			sid := uuid.New()
			s.exec(`INSERT INTO course_sections (id, course_id, owner_id, title, position) VALUES ($1, $2, $3, $4, $5)`, sid, id, owner, sec[0], i)
			// The section's own content: a link; each chapter: a page.
			s.exec(`INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, url, position) VALUES ($1, $2, $3, $4, 'link', $5, 'https://fr.wikipedia.org/wiki/Algorithmique', 0)`,
				uuid.New(), id, owner, sid, "Pour aller plus loin : "+sec[0])
			for j, ch := range sec[1:] {
				cid := uuid.New()
				s.exec(`INSERT INTO course_sections (id, course_id, owner_id, parent_id, title, position) VALUES ($1, $2, $3, $4, $5, $6)`, cid, id, owner, sid, ch, j)
				s.exec(`INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, body_md, position) VALUES ($1, $2, $3, $4, 'page', $5, $6, 0)`,
					uuid.New(), id, owner, cid, ch, "## "+ch+"\n\nNotes de cours. Les exercices sont en fin de page.\n\n- Point 1\n- Point 2\n\n> À retenir : relisez le chapitre précédent.")
			}
		}
		return id
	}
	algo := course(nadia, "Algorithmique et structures de données", "Les bases de l'algorithmique : complexité, tris, structures de données.", syllabusAlgo, [][]string{
		{"Introduction", "Pourquoi l'algorithmique ?", "Notation et complexité"},
		{"Algorithmes de tri", "Tris quadratiques", "Tri fusion", "Tri rapide"},
		{"Structures de données", "Piles et files", "Arbres binaires de recherche"},
	})
	// The question bank of the first course (M3-T01): each choice type.
	question := func(courseID, owner uuid.UUID, kind, prompt, data, key string, points float64, tags ...string) {
		s.exec(`INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, default_points, tags) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9)`,
			db.NewID(), courseID, owner, kind, prompt, data, key, points, tags)
	}
	// choices builds a choice question's data and key: a text starting with "*" is a right choice.
	choices := func(partial bool, texts ...string) (string, string) {
		type choice struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		}
		var cs []choice
		right := []string{}
		for _, t := range texts {
			id := db.NewID().String()
			if strings.HasPrefix(t, "*") {
				t = t[1:]
				right = append(right, id)
			}
			cs = append(cs, choice{ID: id, Text: t})
		}
		data, _ := json.Marshal(map[string]any{"choices": cs, "partial_credit": partial})
		key, _ := json.Marshal(map[string]any{"correct": right})
		return string(data), string(key)
	}
	d, k := choices(false, "O(n)", "*O(n log n)", "O(n²)", "O(log n)")
	question(algo, nadia, "single", "Quelle est la complexité en temps du **tri fusion** dans le pire cas ?", d, k, 2, "Tris", "Complexité")
	d, k = choices(true, "*Tri fusion", "Tri rapide", "*Tri par insertion", "Tri par tas")
	question(algo, nadia, "multiple", "Parmi ces tris, lesquels sont **stables** ?", d, k, 2, "Tris")
	d, k = choices(false, "*Pile (LIFO)", "File (FIFO)", "Tas")
	question(algo, nadia, "single", "Quelle structure utilise-t-on pour un parcours en profondeur itératif ?\n\n```python\ndef dfs(graphe, depart):\n    a_voir = [depart]\n    ...\n```", d, k, 1, "Structures")
	question(algo, nadia, "true_false", "La recherche dans un arbre binaire de recherche est toujours en `O(log n)`.", `{}`, `{"value":false}`, 1, "Structures", "Complexité")
	question(algo, nadia, "true_false", "ترتيب الدمج خوارزمية من نوع «فرّق تسد».", `{}`, `{"value":true}`, 1, "Tris")

	question(algo, nadia, "numeric", "Combien de comparaisons fait, au pire, une recherche dichotomique dans un tableau trié de **1024** éléments ?", `{}`, `{"number":11}`, 1, "Complexité")
	question(algo, nadia, "numeric", "Donnez log₂(10) à 0,01 près.", `{}`, `{"number":3.32,"tolerance":0.01}`, 1, "Complexité")
	question(algo, nadia, "short_text", "Quelle structure de données fonctionne en « dernier entré, premier sorti » ?", `{}`, `{"accepted":["pile","une pile","stack","مكدس"]}`, 1, "Structures")

	{
		// A word-bag question (M3-T03): the stored prompt holds numbered blanks.
		words := map[string]string{}
		var bag []map[string]string
		for _, w := range []string{"fusion", "log", "moitiés", "pivot", "quadratique", "tas"} { // the stored order: by text
			words[w] = db.NewID().String()
			bag = append(bag, map[string]string{"id": words[w], "text": w})
		}
		data, _ := json.Marshal(map[string]any{"blanks": 3, "words": bag})
		key, _ := json.Marshal(map[string]any{"blanks": []string{words["fusion"], words["moitiés"], words["log"]}})
		question(algo, nadia, "word_bag", "Le tri [[1]] coupe le tableau en deux [[2]], les trie puis les fusionne : sa complexité est en `O(n` [[3]] `n)`.", string(data), string(key), 3, "Tris")
	}

	bdd := course(nadia, "Bases de données", "Modèle relationnel, SQL, normalisation.", syllabusBDD, [][]string{
		{"Le modèle relationnel", "Relations et clés", "Algèbre relationnelle"},
		{"SQL", "Requêtes simples", "Jointures", "Agrégats"},
	})
	reseaux := course(omar, "Réseaux informatiques", "Modèle OSI, TCP/IP, routage.", "# Réseaux\n\n1. Modèle OSI\n2. TCP/IP\n3. Routage\n\nالمرجع: Tanenbaum, *Computer Networks*.", [][]string{
		{"Couches basses", "Couche physique", "Couche liaison"},
		{"TCP/IP"},
	})

	type class struct {
		id, org uuid.UUID
		groups  map[string]uuid.UUID
	}
	newClass := func(org, owner, courseID uuid.UUID, title string, groups [][2]string) class {
		c := class{id: uuid.New(), org: org, groups: map[string]uuid.UUID{}}
		s.exec(`INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, join_auto_approve) VALUES ($1, $2, $3, $4, $5, $6, $7, false)`,
			c.id, org, courseID, semesters[org], owner, title, joinCode())
		for _, g := range groups {
			gid := uuid.New()
			s.exec(`INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, $4, $5)`, gid, org, c.id, g[0], g[1])
			c.groups[g[1]] = gid
		}
		return c
	}
	l3 := newClass(uh2, nadia, algo, "L3 Informatique — Algorithmique", [][2]string{{"cours", "Amphi"}, {"td", "TD1"}, {"td", "TD2"}, {"tp", "TP1"}, {"tp", "TP2"}})
	// Grade categories of the first class (M3-T04).
	for i, cat := range []struct {
		name   string
		weight float64
	}{{"Contrôle continu", 30}, {"Travaux pratiques", 20}, {"Examen final", 50}} {
		s.exec(`INSERT INTO grade_categories (id, org_id, class_id, name, weight, position) VALUES ($1, $2, $3, $4, $5, $6)`, db.NewID(), uh2, l3.id, cat.name, cat.weight, i)
	}
	smi := newClass(uh2, omar, reseaux, "L2 SMI — Réseaux", [][2]string{{"cours", "Amphi"}, {"td", "TD1"}})
	gl := newClass(ensias, nadia, bdd, "1A Génie logiciel — Bases de données", [][2]string{{"cours", "Amphi"}, {"td", "G1"}, {"td", "G2"}})

	// Release settings (M2-T06) in L3: the first section and its chapters
	// visible, the second opening in a week, the third hidden.
	rows, err := s.tx.Query(s.ctx, `SELECT id, parent_id, position FROM course_sections WHERE course_id = $1 ORDER BY depth, position`, algo)
	if err != nil {
		return err
	}
	type sec struct {
		id     uuid.UUID
		parent *uuid.UUID
		pos    int32
	}
	var secs []sec
	for rows.Next() {
		var x sec
		_ = rows.Scan(&x.id, &x.parent, &x.pos)
		secs = append(secs, x)
	}
	rows.Close()
	top := map[uuid.UUID]int32{}
	for _, x := range secs {
		if x.parent == nil {
			top[x.id] = x.pos
		}
	}
	for _, x := range secs {
		pos := x.pos
		if x.parent != nil {
			pos = top[*x.parent]
		}
		switch pos {
		case 0:
			s.exec(`INSERT INTO class_section_release (class_id, org_id, section_id, mode, released_at, updated_by) VALUES ($1, $2, $3, 'visible', now(), $4)`, l3.id, uh2, x.id, nadia)
		case 1:
			s.exec(`INSERT INTO class_section_release (class_id, org_id, section_id, mode, opens_at, updated_by) VALUES ($1, $2, $3, 'scheduled', now() + interval '7 days', $4)`, l3.id, uh2, x.id, nadia)
		}
	}

	// Students and memberships.
	type member struct{ id, account uuid.UUID }
	student := func(org uuid.UUID, email string, withID bool) uuid.UUID {
		id := uuid.New()
		name := firstNames[s.n%len(firstNames)] + " " + lastNames[(s.n*7)%len(lastNames)]
		var nameAr *string
		if s.n%3 != 2 {
			ar := firstNamesAr[s.n%len(firstNamesAr)] + " " + lastNamesAr[(s.n*7)%len(lastNamesAr)]
			nameAr = &ar
		}
		s.n++
		s.exec(`INSERT INTO accounts (id, kind, org_id, email, email_verified_at, password_hash, display_name, display_name_ar, last_seen_at) VALUES ($1, 'student', $2, $3, now(), $4, $5, $6, now() - interval '1 day')`,
			id, org, email, s.hash(studentPwd), name, nameAr)
		if withID {
			s.exec(`INSERT INTO student_profiles (account_id, org_id, institutional_id, institutional_id_confirmed_at) VALUES ($1, $2, $3, now())`, id, org, fmt.Sprintf("R13%06d", 1000+s.n))
		}
		return id
	}
	join := func(c class, account uuid.UUID, status string, groups ...string) member {
		m := member{id: uuid.New(), account: account}
		s.exec(`INSERT INTO class_members (id, org_id, class_id, account_id, status, joined_at) VALUES ($1, $2, $3, $4, $5, now() - interval '30 days')`, m.id, c.org, c.id, account, status)
		for _, g := range groups {
			kind := map[byte]string{'A': "cours", 'T': "td", 'G': "td"}[g[0]]
			if strings.HasPrefix(g, "TP") {
				kind = "tp"
			}
			s.exec(`INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, $5)`, m.id, c.groups[g], c.id, c.org, kind)
		}
		return m
	}
	var l3Members, smiMembers, glMembers []member
	td := map[uuid.UUID]string{}
	for i := 1; i <= 40; i++ {
		acct := student(uh2, fmt.Sprintf("etudiant%d@kourassa.local", i), i%5 != 0)
		switch {
		case i <= 36:
			g, tp := "TD1", "TP1"
			if i%2 == 0 {
				g, tp = "TD2", "TP2"
			}
			m := join(l3, acct, "active", "Amphi", g, tp)
			l3Members = append(l3Members, m)
			td[m.id] = g
		default:
			join(l3, acct, "pending")
		}
		if i <= 24 {
			smiMembers = append(smiMembers, join(smi, acct, "active", "Amphi", "TD1"))
		}
	}
	for i := 1; i <= 12; i++ {
		acct := student(ensias, fmt.Sprintf("ensias%d@kourassa.local", i), true)
		g := "G1"
		if i > 6 {
			g = "G2"
		}
		glMembers = append(glMembers, join(gl, acct, "active", "Amphi", g))
	}

	// Past sessions: weekly, alternating TD1/TD2 and the whole class.
	statuses := func() (string, string) { // status, source
		switch r := pick(100); {
		case r < 72:
			return "present", []string{"qr", "qr", "qr", "code"}[pick(4)]
		case r < 82:
			return "late", "qr"
		default:
			return "absent", "auto_close"
		}
	}
	session := func(c class, owner uuid.UUID, group string, opened time.Time, members []member, open bool) uuid.UUID {
		id := uuid.New()
		var gid *uuid.UUID
		if group != "" {
			g := c.groups[group]
			gid = &g
		}
		if open {
			s.exec(`INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
				VALUES ($1, $2, $3, $4, 'open', $5, $6, 10, $7, $8)`, id, c.org, c.id, gid, opened, opened.Add(sessionLength), secret(), owner)
		} else {
			s.exec(`INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, opened_at, ends_at, closed_at, late_after_minutes, secret, created_by)
				VALUES ($1, $2, $3, $4, 'closed', $5, $6, $6, 10, $7, $8)`, id, c.org, c.id, gid, opened, opened.Add(sessionLength), secret(), owner)
		}
		for _, m := range members {
			if group != "" && group != "Amphi" && td[m.id] != "" && td[m.id] != group {
				continue
			}
			if open && pick(3) == 0 {
				continue // not checked in yet
			}
			st, src := statuses()
			var at *time.Time
			if st != "absent" {
				t := opened.Add(time.Duration(pick(8)) * time.Minute)
				if st == "late" {
					t = opened.Add(time.Duration(12+pick(20)) * time.Minute)
				}
				at = &t
			} else if open {
				continue
			}
			s.exec(`INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, checked_in_at, source, check_in_ip, check_in_user_agent)
				VALUES ($1, $2, $3, $4, $5, $6, $7, CASE WHEN $6::timestamptz IS NULL THEN NULL ELSE '41.250.10.20'::inet END,
				        CASE WHEN $6::timestamptz IS NULL THEN NULL ELSE 'Mozilla/5.0 (Linux; Android 14)' END)`,
				id, m.id, c.id, c.org, st, at, src)
		}
		return id
	}
	day := func(weeksAgo int, hour int) time.Time {
		d := time.Date(now.Year(), now.Month(), now.Day(), hour, 30, 0, 0, time.Local).AddDate(0, 0, -7*weeksAgo)
		return d
	}
	var l3Sessions []uuid.UUID
	for w := 6; w >= 1; w-- {
		l3Sessions = append(l3Sessions, session(l3, nadia, "", day(w, 8), l3Members, false))
		l3Sessions = append(l3Sessions, session(l3, nadia, "TD1", day(w, 10), l3Members, false))
		l3Sessions = append(l3Sessions, session(l3, nadia, "TD2", day(w, 14), l3Members, false))
	}
	for w := 4; w >= 1; w-- {
		session(smi, omar, "", day(w, 9), smiMembers, false)
		session(gl, nadia, "", day(w, 11), glMembers, false)
	}
	// One open now: TD1, started 20 minutes ago.
	session(l3, nadia, "TD1", now.Add(-20*time.Minute), l3Members, true)

	// Justifications on absences, corrections, marks and a private note.
	var absences []struct{ session, member uuid.UUID }
	rows, err = s.tx.Query(s.ctx, `SELECT session_id, member_id FROM attendance_records WHERE class_id = $1 AND status = 'absent' ORDER BY session_id, member_id LIMIT 6`, l3.id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var a struct{ session, member uuid.UUID }
		_ = rows.Scan(&a.session, &a.member)
		absences = append(absences, a)
	}
	rows.Close()
	notes := []string{"Rendez-vous médical à l'hôpital, certificat à suivre.", "Grève des transports, bus 7 supprimé.", "كنت مريضا، الشهادة الطبية مرفقة.", "Décès d'un proche.", "Convocation administrative."}
	for i, a := range absences {
		if i >= len(notes) {
			break
		}
		switch i {
		case 0, 1, 2: // pending
			s.exec(`INSERT INTO absence_justifications (id, org_id, class_id, session_id, member_id, note, status, created_at) VALUES ($1, $2, $3, $4, $5, $6, 'pending', now() - interval '2 days')`,
				uuid.New(), uh2, l3.id, a.session, a.member, notes[i])
		case 3: // approved: the record is excused
			s.exec(`INSERT INTO absence_justifications (id, org_id, class_id, session_id, member_id, note, status, decided_by, decided_at, decision_note) VALUES ($1, $2, $3, $4, $5, $6, 'approved', $7, now() - interval '1 day', 'Bon courage.')`,
				uuid.New(), uh2, l3.id, a.session, a.member, notes[i], nadia)
			s.exec(`UPDATE attendance_records SET status = 'excused', corrected_by = $3, correction_reason = 'Justificatif accepté' WHERE session_id = $1 AND member_id = $2`, a.session, a.member, nadia)
		case 4:
			s.exec(`INSERT INTO absence_justifications (id, org_id, class_id, session_id, member_id, note, status, decided_by, decided_at, decision_note) VALUES ($1, $2, $3, $4, $5, $6, 'rejected', $7, now() - interval '1 day', 'Un justificatif officiel est nécessaire.')`,
				uuid.New(), uh2, l3.id, a.session, a.member, notes[i], nadia)
		}
	}
	tags := map[int16][]string{1: {"answer", "question", "help", "board"}, -1: {"chatter", "phone", "unprepared"}}
	for i := 0; i < 30; i++ {
		m := l3Members[pick(len(l3Members))]
		v := int16(1)
		if pick(4) == 0 {
			v = -1
		}
		s.exec(`INSERT INTO participation_marks (id, org_id, class_id, member_id, session_id, value, tag, created_by, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now() - make_interval(days => $9))`,
			uuid.New(), uh2, l3.id, m.id, l3Sessions[len(l3Sessions)-1-pick(3)], v, tags[v][pick(len(tags[v]))], nadia, pick(20))
	}
	s.exec(`INSERT INTO member_notes (member_id, org_id, class_id, body, updated_by) VALUES ($1, $2, $3, 'Très investie en TD ; à encourager pour le projet.', $4)`,
		l3Members[0].id, uh2, l3.id, nadia)
	_ = admin
	return nil
}

const syllabusAlgo = "# Algorithmique et structures de données\n\n" +
	"**Volume horaire :** 24 h de cours, 24 h de TD, 12 h de TP.\n\n" +
	"## Objectifs\n\n- Analyser la complexité d'un algorithme\n- Choisir et implémenter un tri adapté\n- Utiliser les structures de données classiques\n\n" +
	"## Planning\n\n| Semaine | Cours | TD/TP |\n|---|---|---|\n| 1–2 | Complexité | Exercices de calcul |\n| 3–5 | Tris | TP : tri fusion en Python |\n| 6–8 | Piles, files, arbres | TP : ABR |\n\n" +
	"## Exemple\n\n```python\ndef tri_insertion(t):\n    for i in range(1, len(t)):\n        x, j = t[i], i - 1\n        while j >= 0 and t[j] > x:\n            t[j + 1] = t[j]\n            j -= 1\n        t[j + 1] = x\n    return t\n```\n\n" +
	"## Évaluation\n\nContrôle continu 40 %, examen final 60 %. Rattrapage : la meilleure des deux notes.\n\n" +
	"## المراجع\n\nكتاب *Introduction to Algorithms* لكورمن وآخرين، الفصول 1 إلى 12.\n"

const syllabusBDD = "# Bases de données\n\n## Programme\n\n1. Modèle relationnel\n2. SQL\n3. Normalisation (1FN à 3FN)\n\n" +
	"```sql\nSELECT e.nom, count(*) AS absences\nFROM etudiants e JOIN presences p ON p.etudiant_id = e.id\nWHERE p.statut = 'absent'\nGROUP BY e.nom;\n```\n"
