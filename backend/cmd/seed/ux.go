package main

// The UX demo seed (UX0-T03, `make seed-ux`): the organisation, classes,
// people and figures drawn in docs/ui-redesign/mockups/, so a screen can be
// compared with its artboard. It is added to the base seed (same guard, same
// owner connection, same single transaction); the base accounts keep working.
// docs/ui-redesign/README.md lists which figures it reproduces.

import (
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
)

const uxMarker = "uh2-fs" // the demo org's slug: present means the UX seed ran

type uxMember struct {
	id, account uuid.UUID
	name        string
}

type uxClass struct {
	id, org uuid.UUID
	groups  map[string]uuid.UUID
	members []uxMember // the active students, in creation order
}

// spread returns n values on a step grid within [0, max] whose mean is
// target (to within half a step over n), spread around it deterministically.
func spread(n int, target, max, step, amp float64, seed int) []float64 {
	q := func(x float64) float64 { return math.Round(math.Max(0, math.Min(max, x))/step) * step }
	base := make([]float64, n)
	for i := range base {
		base[i] = target + amp*math.Sin(float64(i*7+seed)*1.7)
	}
	out := make([]float64, n)
	mean := func() float64 {
		t := 0.0
		for _, v := range out {
			t += v
		}
		return t / float64(n)
	}
	shift := 0.0
	for it := 0; it < 100; it++ {
		for i := range out {
			out[i] = q(base[i] + shift)
		}
		d := target - mean()
		if math.Abs(d) < 0.004 {
			break
		}
		shift += d
	}
	for k := 0; k < n*8; k++ {
		d := target - mean()
		if math.Abs(d) <= step/(2*float64(n))+1e-9 {
			break
		}
		j := k % n
		if d > 0 && out[j]+step <= max {
			out[j] += step
		} else if d < 0 && out[j]-step >= 0 {
			out[j] -= step
		}
	}
	return out
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

// The students of the L3 class: the base seed's name generator (so the
// Students artboard's names and Apogée numbers come out the same), with the
// names the Discussion artboard draws at a few places.
var uxL3Names = map[int]string{1: "Youssef Amrani", 2: "Salma Bennani", 5: "Omar Berrada", 6: "Imane Kettani", 7: "Hamza Mouline", 32: "Yasmine Alaoui"}

// The GI2 class: the names of the Devoirs and Notes artboards, then others.
var uxGI2Names = []string{"Amina Raji", "Aya Nouri", "Brahim Fikri", "Brahim Khalfi", "Hasnae Bouhaddou", "Hicham Lahlou", "Hicham Rifi",
	"Ilham Hamdaoui", "Imad Akhannouch", "Imane Zniber", "Karim Agouram", "Khalid Laraki", "Lahcen Hamdaoui",
	"Mehdi Alami", "Meryem Tahiri", "Mohamed Cherkaoui", "Nabil Haddad", "Nadia Slimani", "Nawal Fassi", "Omar Skalli", "Rachid Amine",
	"Rim Benkirane", "Saad Lamrani", "Safae Moussaoui", "Said Ghazi", "Salma Rhazi", "Sanae Berbich", "Soufiane Zahidi", "Tarik Maazouz",
	"Wafae Jebari", "Yassine Qadiri", "Yousra Belhaj", "Zakaria Ouali", "Zineb Hajji", "Hajar Mrani", "Ayman Daoudi", "Kenza Bargach", "Ouafae Sbai"}

var uxAlgoBank = [][2]string{ // statement, true|false
	{"Le tri fusion a une complexité en `O(n log n)` dans le pire cas.", "t"}, {"Le tri rapide est toujours en `O(n log n)`.", "f"},
	{"Le tri par insertion est stable.", "t"}, {"Le tri par tas est stable.", "f"}, {"Une pile fonctionne en dernier entré, premier sorti.", "t"},
	{"Une file fonctionne en dernier entré, premier sorti.", "f"}, {"La recherche dichotomique exige un tableau trié.", "t"},
	{"Un arbre binaire de recherche équilibré a une hauteur en `O(log n)`.", "t"}, {"Un parcours en largeur utilise une pile.", "f"},
	{"Un parcours en profondeur peut s'écrire avec une pile.", "t"}, {"Insérer en tête d'une liste chaînée est en `O(1)`.", "t"},
	{"Accéder au k-ième élément d'une liste chaînée est en `O(1)`.", "f"}, {"Le tri par sélection fait `O(n²)` comparaisons.", "t"},
	{"Un tas min a son minimum à la racine.", "t"}, {"Le tri à bulles est en `O(n log n)`.", "f"}, {"Un graphe connexe a au moins `n - 1` arêtes.", "t"},
	{"La récurrence `T(n) = 2T(n/2) + n` donne `O(n log n)`.", "t"}, {"Un ABR peut contenir deux clés égales sans règle supplémentaire.", "f"},
	{"Le tri par comptage compare les éléments entre eux.", "f"}, {"Une file de priorité peut se réaliser avec un tas.", "t"},
	{"La complexité en espace du tri fusion est `O(1)`.", "f"}, {"Le tri rapide choisit un pivot.", "t"}, {"Un tableau est un type de liste chaînée.", "f"},
	{"Un parcours en largeur trouve un plus court chemin non pondéré.", "t"}}

var uxBDDBank = [][2]string{
	{"Un index B-tree accélère les recherches par égalité et par intervalle.", "t"}, {"`EXPLAIN ANALYZE` exécute réellement la requête.", "t"},
	{"Un index accélère toujours les écritures.", "f"}, {"Le mode WAL permet la restauration à un instant donné.", "t"},
	{"La règle 3-2-1 impose trois copies sur deux supports dont une hors site.", "t"}, {"Un `VACUUM` rend l'espace libre au système d'exploitation dans tous les cas.", "f"},
	{"Une jointure par hachage est efficace sans index.", "t"}, {"Le RPO mesure la durée maximale d'une remise en service.", "f"},
	{"Le RTO mesure la durée maximale d'une remise en service.", "t"}, {"Un plan d'exécution est choisi d'après des statistiques.", "t"},
	{"Une sauvegarde logique copie les fichiers de données.", "f"}, {"Une requête lente peut venir d'un balayage séquentiel d'une grande table.", "t"}}

func (s *seeder) uxQuestions(course, owner uuid.UUID, bank [][2]string, essay string) []uuid.UUID {
	var ids []uuid.UUID
	for i, b := range bank {
		id := db.NewID()
		key := `{"value":false}`
		if b[1] == "t" {
			key = `{"value":true}`
		}
		s.exec(`INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, default_points, tags) VALUES ($1, $2, $3, 'true_false', $4, '{}', $5::jsonb, 1, $6)`,
			id, course, owner, b[0], key, []string{[]string{"Cours", "Complexité", "Structures"}[i%3]})
		ids = append(ids, id)
	}
	if essay != "" {
		id := db.NewID()
		s.exec(`INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, default_points, tags) VALUES ($1, $2, $3, 'essay', $4, '{}', '{}', 2, '{}')`,
			id, course, owner, essay)
		ids = append(ids, id)
	}
	return ids
}

func (s *seeder) uxCourse(owner uuid.UUID, title, desc string, outline [][]string) (uuid.UUID, map[string]uuid.UUID) {
	id := uuid.New()
	chapters := map[string]uuid.UUID{}
	s.exec(`INSERT INTO courses (id, owner_id, title, description, language, syllabus_md) VALUES ($1, $2, $3, $4, 'fr', $5)`, id, owner, title, desc, syllabusAlgo)
	page := func(chapter uuid.UUID, title, body string, pos int) {
		s.exec(`INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, body_md, position) VALUES ($1, $2, $3, $4, 'page', $5, $6, $7)`, uuid.New(), id, owner, chapter, title, body, pos)
	}
	link := func(chapter uuid.UUID, title, url string, pos int) {
		s.exec(`INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, url, position) VALUES ($1, $2, $3, $4, 'link', $5, $6, $7)`, uuid.New(), id, owner, chapter, title, url, pos)
	}
	for i, sec := range outline {
		sid := uuid.New()
		s.exec(`INSERT INTO course_sections (id, course_id, owner_id, title, position) VALUES ($1, $2, $3, $4, $5)`, sid, id, owner, sec[0], i)
		for j, ch := range sec[1:] {
			cid := uuid.New()
			chapters[ch] = cid
			s.exec(`INSERT INTO course_sections (id, course_id, owner_id, parent_id, title, position) VALUES ($1, $2, $3, $4, $5, $6)`, cid, id, owner, sid, ch, j)
		}
	}
	generic := func(ch string) string {
		return "## " + ch + "\n\nNotes de cours.\n\n- Définitions\n- Exemples\n- Exercices en fin de page"
	}
	for _, ch := range []string{"Pourquoi l’algorithmique ?", "Notation et complexité", "Tris quadratiques", "Tri rapide", "Listes chaînées", "Arbres binaires de recherche", "Parcours en largeur et en profondeur"} {
		page(chapters[ch], ch, generic(ch), 0)
	}
	page(chapters["Tris quadratiques"], "Tri par insertion", generic("Tri par insertion"), 1)
	page(chapters["Tris quadratiques"], "Tri par sélection", generic("Tri par sélection"), 2)
	page(chapters["Tri fusion"], "Principe du tri fusion", "## Principe\n\nLe tri fusion applique **diviser pour régner** :\n\n1. couper le tableau en deux moitiés ;\n2. trier chaque moitié récursivement ;\n3. fusionner les deux moitiés triées.\n\nComplexité : $O(n \\log n)$ dans tous les cas.", 0)
	page(chapters["Tri fusion"], "Complexité du tri fusion", generic("Complexité du tri fusion"), 1)
	link(chapters["Tri fusion"], "Démonstration pas à pas", "https://www.youtube.com/watch?v=4VqmGXwpLqc", 2)
	link(chapters["Tri fusion"], "Visualisation interactive des tris", "https://visualgo.net/fr/sorting", 3)
	return id, chapters
}

func (s *seeder) runUX() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	loc, err := time.LoadLocation("Africa/Casablanca")
	if err != nil {
		return err
	}
	now := time.Now()
	at := func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, loc) }
	var nadia uuid.UUID
	if err := s.tx.QueryRow(s.ctx, `SELECT id FROM accounts WHERE email = 'nadia@kourassa.local' AND kind = 'professor'`).Scan(&nadia); err != nil {
		return fmt.Errorf("the base seed's professor is missing: %w", err)
	}

	org, year, sem := uuid.New(), uuid.New(), uuid.New()
	s.exec(`INSERT INTO orgs (id, name, slug) VALUES ($1, 'Université Hassan II — FS', $2)`, org, uxMarker)
	s.exec(`INSERT INTO academic_years (id, org_id, label, starts_on, ends_on) VALUES ($1, $2, '2026-2027', '2026-09-01', '2027-08-31')`, year, org)
	s.exec(`INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) VALUES ($1, $2, $3, 'S1', '2026-09-01', '2027-01-31'), ($4, $2, $3, 'S2', '2027-02-01', '2027-06-30')`, sem, org, year, uuid.New())
	s.exec(`INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, org, nadia)

	// ---- Courses.
	algo, _ := s.uxCourse(nadia, "Algorithmique et structures de données", "Les bases de l’algorithmique : complexité, tris, structures de données.", [][]string{
		{"Introduction", "Pourquoi l’algorithmique ?", "Notation et complexité"},
		{"Algorithmes de tri", "Tris quadratiques", "Tri fusion", "Tri rapide"},
		{"Structures de données", "Piles et files", "Listes chaînées", "Arbres binaires de recherche"},
		{"Graphes", "Parcours en largeur et en profondeur"},
	})
	algoQ := s.uxQuestions(algo, nadia, uxAlgoBank, "")
	bdd := uuid.New()
	s.exec(`INSERT INTO courses (id, owner_id, title, description, language, syllabus_md) VALUES ($1, $2, 'Administration et optimisation des bases de données', 'Sauvegarde, restauration, index, plans d’exécution et optimisation de requêtes.', 'fr', $3)`, bdd, nadia, syllabusBDD)
	bddQ := s.uxQuestions(bdd, nadia, uxBDDBank, "Expliquez comment vous diagnostiqueriez une requête lente sur une table de 10 millions de lignes.")

	// ---- Classes, groups, joined students.
	newClass := func(title string, courseID uuid.UUID, code string, groups [][2]string) *uxClass {
		c := &uxClass{id: uuid.New(), org: org, groups: map[string]uuid.UUID{}}
		s.exec(`INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, join_auto_approve, chat_class_enabled, chat_dm_enabled) VALUES ($1, $2, $3, $4, $5, $6, $7, false, true, true)`,
			c.id, org, courseID, sem, nadia, title, code)
		for _, g := range groups {
			gid := uuid.New()
			s.exec(`INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, $4, $5)`, gid, org, c.id, g[0], g[1])
			c.groups[g[1]] = gid
		}
		return c
	}
	l3 := newClass("L3 Informatique — Algorithmique", algo, "MPE8NWM6", [][2]string{{"cours", "Amphi"}, {"td", "TD1"}, {"td", "TD2"}, {"tp", "TP1"}, {"tp", "TP2"}})
	gi2 := newClass("Administration et optimisation des bases de données — GI2", bdd, "SCAYEUWC", [][2]string{{"cours", "Amphi"}, {"td", "G1"}, {"td", "G2"}})

	account := func(email, name string, apogee string) uuid.UUID {
		id := uuid.New()
		s.exec(`INSERT INTO accounts (id, kind, org_id, email, email_verified_at, password_hash, display_name, last_seen_at) VALUES ($1, 'student', $2, $3, now(), $4, $5, now() - interval '1 day')`,
			id, org, email, s.hash(studentPwd), name)
		if apogee != "" {
			s.exec(`INSERT INTO student_profiles (account_id, org_id, institutional_id, institutional_id_confirmed_at) VALUES ($1, $2, $3, now())`, id, org, apogee)
		}
		return id
	}
	join := func(c *uxClass, acct uuid.UUID, name, status string, groups ...string) uxMember {
		m := uxMember{id: uuid.New(), account: acct, name: name}
		s.exec(`INSERT INTO class_members (id, org_id, class_id, account_id, status, joined_at) VALUES ($1, $2, $3, $4, $5, now() - interval '60 days')`, m.id, org, c.id, acct, status)
		for _, g := range groups {
			kind := "td"
			switch {
			case g == "Amphi":
				kind = "cours"
			case len(g) == 3 && g[:2] == "TP":
				kind = "tp"
			}
			s.exec(`INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, $5)`, m.id, c.groups[g], c.id, org, kind)
		}
		if status == "active" {
			c.members = append(c.members, m)
		}
		return m
	}
	for i := 0; i < 48; i++ {
		name := firstNames[i%len(firstNames)] + " " + lastNames[(i*7)%len(lastNames)]
		if o, ok := uxL3Names[i]; ok {
			name = o
		}
		apogee := fmt.Sprintf("R13%06d", 1001+i)
		if i == 26 { // Douae Idrissi: "—" on the Students artboard
			apogee = ""
		}
		acct := account(fmt.Sprintf("ux.etudiant%d@kourassa.local", i+1), name, apogee)
		td := "TD1"
		if i >= 24 {
			td = "TD2"
		}
		groups := []string{"Amphi", td}
		switch {
		case i == 26:
		case i%2 == 0:
			groups = append(groups, "TP1")
		default:
			groups = append(groups, "TP2")
		}
		join(l3, acct, name, "active", groups...)
	}
	for i, name := range []string{"Yassine Alami", "Sanae El Fassi", "Hajar Mouline"} {
		join(l3, account(fmt.Sprintf("ux.demande%d@kourassa.local", i+1), name, ""), name, "pending")
	}
	for i, name := range uxGI2Names {
		g := "G1"
		if i >= 19 {
			g = "G2"
		}
		join(gi2, account(fmt.Sprintf("ux.gi2.%d@kourassa.local", i+1), name, fmt.Sprintf("R14%06d", 2001+i)), name, "active", "Amphi", g)
	}
	for i, name := range []string{"Marouane Saidi", "Loubna Chafik", "Anouar Bakkali"} {
		join(gi2, account(fmt.Sprintf("ux.gi2.demande%d@kourassa.local", i+1), name, ""), name, "pending")
	}
	s.exec(`UPDATE class_members SET chat_muted_at = now() WHERE id = $1`, l3.members[0].id) // Amina Benali: "Muet"

	// ---- Course content released in L3: the first section visible, the
	// second opening on 24 Nov, the others hidden (the Supports artboard).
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
			s.exec(`INSERT INTO class_section_release (class_id, org_id, section_id, mode, released_at, updated_by) VALUES ($1, $2, $3, 'visible', now(), $4)`, l3.id, org, x.id, nadia)
		case 1:
			s.exec(`INSERT INTO class_section_release (class_id, org_id, section_id, mode, opens_at, updated_by) VALUES ($1, $2, $3, 'scheduled', $4, $5)`, l3.id, org, x.id, at(2026, 11, 24, 8, 30), nadia)
		}
	}

	// ---- Attendance.
	session := func(c *uxClass, opened time.Time, status string, statuses []string) uuid.UUID {
		id := uuid.New()
		ends := opened.Add(sessionLength)
		switch status {
		case "closed":
			s.exec(`INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, closed_at, late_after_minutes, secret, created_by) VALUES ($1, $2, $3, 'closed', $4, $5, $5, 10, $6, $7)`, id, org, c.id, opened, ends, secret(), nadia)
		default:
			s.exec(`INSERT INTO attendance_sessions (id, org_id, class_id, status, planned_for, ends_at, late_after_minutes, secret, created_by) VALUES ($1, $2, $3, 'planned', $4, $5, 10, $6, $7)`, id, org, c.id, opened, ends, secret(), nadia)
		}
		for i, st := range statuses {
			var checked *time.Time
			src := "auto_close"
			if st != "absent" {
				t := opened.Add(time.Duration(1+(i*3)%8) * time.Minute)
				src = []string{"qr", "qr", "qr", "code"}[i%4]
				if st == "late" {
					t = opened.Add(time.Duration(12+(i*5)%20) * time.Minute)
					src = "qr"
				}
				checked = &t
			}
			s.exec(`INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, checked_in_at, source, check_in_ip, check_in_user_agent)
				VALUES ($1, $2, $3, $4, $5, $6, $7, CASE WHEN $6::timestamptz IS NULL THEN NULL ELSE '41.250.10.20'::inet END,
				        CASE WHEN $6::timestamptz IS NULL THEN NULL ELSE 'Mozilla/5.0 (Linux; Android 14)' END)`,
				id, c.members[i].id, c.id, org, st, checked, src)
		}
		return id
	}
	// L3: the Main artboard's chart (92 88 90 85 79 89 84 %, an eighth at
	// 88 so the 8-session mean is 87 %), 5 late on the last one, and two
	// students under 70 % (Achraf Naciri, Ayoub Alaoui).
	attended := []int{44, 42, 43, 41, 38, 43, 40, 42}
	lates := []int{2, 3, 2, 3, 4, 2, 3, 5}
	achraf, ayoub := 25, 9
	achrafAbsent := map[int]bool{1: true, 3: true, 4: true, 6: true, 7: true}
	ayoubAbsent := map[int]bool{4: true, 6: true, 7: true}
	next := at(2026, 11, 20, 8, 30)
	for next.Before(now) {
		next = next.AddDate(0, 0, 7)
	}
	var l3Sessions []uuid.UUID
	rr := 0
	for k := 0; k < 8; k++ {
		st := make([]string, len(l3.members))
		for i := range st {
			st[i] = "present"
		}
		absent := 48 - attended[k]
		if achrafAbsent[k] {
			st[achraf] = "absent"
			absent--
		}
		if ayoubAbsent[k] {
			st[ayoub] = "absent"
			absent--
		}
		for absent > 0 {
			i := rr % 48
			rr++
			if i != achraf && i != ayoub && st[i] == "present" {
				st[i] = "absent"
				absent--
			}
		}
		late := lates[k]
		for i := 47; i >= 0 && late > 0; i-- {
			if st[i] == "present" && i != 0 {
				st[i] = "late"
				late--
			}
		}
		l3Sessions = append(l3Sessions, session(l3, next.AddDate(0, 0, -7*(8-k)), "closed", st))
	}
	session(l3, next, "planned", nil) // "Séance 9 — Arbres binaires de recherche"
	// GI2: the last one (19 Nov) has 31 present of 38.
	for k, present := range []int{31, 33, 34, 32, 35, 33} {
		st := make([]string, 38)
		for i := range st {
			st[i] = "present"
			if (i*5+k*7)%38 >= present {
				st[i] = "absent"
			}
		}
		n := 0
		for _, x := range st {
			if x == "present" {
				n++
			}
		}
		for i := 0; n > present; i++ { // exact count
			if st[i] == "present" {
				st[i] = "absent"
				n--
			}
		}
		for i := 0; n < present; i++ {
			if st[i] == "absent" {
				st[i] = "present"
				n++
			}
		}
		session(gi2, at(2026, 11, 19, 8, 30).AddDate(0, 0, -7*k), "closed", st)
	}
	liveSession := session(gi2, at(2026, 11, 24, 14, 0), "planned", nil)

	// Participation (the Students artboard): +5 +2 +1 -1 +3 +4.
	points := map[int]int{0: 5, 31: 2, 11: 1, 9: -1, 21: 3, 12: 4}
	tagsUp := []string{"answer", "question", "help", "board"}
	for idx, p := range points {
		v, n := int16(1), p
		if p < 0 {
			v, n = -1, -p
		}
		for j := 0; j < n; j++ {
			tag := tagsUp[j%4]
			if v == -1 {
				tag = "chatter"
			}
			s.exec(`INSERT INTO participation_marks (id, org_id, class_id, member_id, session_id, value, tag, created_by, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now() - make_interval(days => $9))`,
				uuid.New(), org, l3.id, l3.members[idx].id, l3Sessions[(idx+j)%8], v, tag, nadia, j+1)
		}
	}

	// ---- Assessments.
	cats := map[string]uuid.UUID{}
	for i, c := range []struct {
		name   string
		weight float64
	}{{"Contrôle continu", 30}, {"Travaux pratiques", 20}, {"Examen final", 50}} {
		id := db.NewID()
		s.exec(`INSERT INTO grade_categories (id, org_id, class_id, name, weight, position) VALUES ($1, $2, $3, $4, $5, $6)`, id, org, gi2.id, c.name, c.weight, i)
		cats[c.name] = id
	}
	catID := func(n string) *uuid.UUID {
		if id, ok := cats[n]; ok {
			return &id
		}
		return nil
	}
	setGrades := func(c *uxClass, assessment uuid.UUID, idx []int, values []float64) {
		for k, i := range idx {
			s.exec(`INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, $5, $6)`, assessment, c.members[i].id, org, c.id, round2(values[k]), nadia)
		}
	}
	rangeIdx := func(from, n, total int) []int {
		var r []int
		for i := 0; i < n; i++ {
			r = append(r, (from+i)%total)
		}
		return r
	}

	// quiz: an assessment of questions with `attempts` students' attempts (the
	// last `grading` of them waiting for an essay grade), averaging mean20.
	quizN := 0
	quiz := func(c *uxClass, title string, cat *uuid.UUID, state string, opens, closes *time.Time, limit *int, qs []uuid.UUID, pts []float64, attempts, grading int, mean20 float64, published bool) uuid.UUID {
		id := db.NewID()
		quizN++
		total := 0.0
		for _, p := range pts {
			total += p
		}
		var pub *time.Time
		if state == "closed" {
			pub = closes
		}
		var gradesPub *time.Time
		if published {
			t := closes.Add(2 * time.Hour)
			gradesPub = &t
		}
		s.exec(`INSERT INTO assessments (id, org_id, class_id, category_id, kind, title, max_points, opens_at, closes_at, time_limit_s, state, published_at, grades_published_at)
			VALUES ($1, $2, $3, $4, 'quiz', $5, $6, $7, $8, $9, $10, $11, $12)`, id, org, c.id, cat, title, total, opens, closes, limit, state, pub, gradesPub)
		for i, q := range qs {
			s.exec(`INSERT INTO assessment_items (assessment_id, org_id, class_id, question_id, points, position) VALUES ($1, $2, $3, $4, $5, $6)`, id, org, c.id, q, pts[i], i)
		}
		if attempts == 0 {
			return id
		}
		scored := attempts - grading
		scores := spread(scored, mean20, 20, 0.25, 4, quizN)
		for k := 0; k < attempts; k++ {
			m := c.members[(k+quizN*3)%len(c.members)]
			aid := db.NewID()
			started := opens.Add(time.Duration(5+(k*11)%60) * time.Minute)
			submitted := started.Add(time.Duration(15+(k*7)%30) * time.Minute)
			if submitted.After(*closes) {
				submitted = closes.Add(-time.Minute)
			}
			state, score := "scored", round2(scores[min(k, scored-1)]*total/20)
			if k >= scored {
				state, score = "grading", round2(total*0.4)
			}
			s.exec(`INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
				VALUES ($1, $2, $3, $4, $5, 1, $6, $7, $8, $9, $10)`, aid, org, c.id, id, m.id, started, *closes, state, submitted, score)
			s.exec(`INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot)
				SELECT $1, $2, i.position, i.question_id, i.points, jsonb_build_object('kind', q.kind, 'prompt_md', q.prompt_md, 'data', q.data, 'key', q.answer_key)
				FROM assessment_items i JOIN questions q ON q.id = i.question_id WHERE i.assessment_id = $3`, aid, org, id)
		}
		return id
	}
	pointsOf := func(n int, total float64) []float64 {
		p := make([]float64, n)
		for i := range p {
			p[i] = round2(total / float64(n))
		}
		p[n-1] = round2(total - round2(total/float64(n))*float64(n-1))
		return p
	}
	ptr := func(t time.Time) *time.Time { return &t }
	limit := func(min int) *int { v := min * 60; return &v }

	// L3 quizzes: Quiz 4 is the Main artboard's (41 of 48 handed in, 13,4).
	for i, q := range []struct {
		title   string
		closes  time.Time
		sub     int
		mean    float64
		pub     bool
		counted int
	}{{"Quiz 1 — Complexité", at(2026, 10, 8, 17, 0), 46, 12.1, true, 5}, {"Quiz 2 — Tris quadratiques", at(2026, 10, 22, 17, 0), 45, 11.6, true, 5},
		{"Quiz 3 — Tri fusion et tri rapide", at(2026, 11, 5, 17, 0), 44, 12.8, true, 5}, {"Quiz 4 — Piles et files", at(2026, 11, 12, 17, 0), 41, 13.4, true, 5}} {
		qs := algoQ[i*5 : i*5+5]
		quiz(l3, q.title, nil, "closed", ptr(q.closes.Add(-24*time.Hour)), ptr(q.closes), limit(30), qs, pointsOf(5, 20), q.sub, 0, q.mean, q.pub)
	}

	// GI2 quizzes (the Quizzes artboard; the dates are the artboard's).
	cc := catID("Contrôle continu")
	quiz(gi2, "Examen blanc", cc, "draft", nil, nil, limit(90), bddQ[:11], func() []float64 {
		p := make([]float64, 11)
		for i := range p {
			p[i] = 1.5
		}
		p[9], p[10] = 2.5, 2.5
		return p
	}(), 0, 0, 0, false)
	quiz(gi2, "Contrôle continu 2", cc, "closed", ptr(at(2026, 11, 19, 10, 0)), ptr(at(2026, 11, 19, 11, 30)), limit(90), bddQ[:8], pointsOf(8, 10), 36, 0, 11.4, false)
	quiz(gi2, "Quiz — chapitre en cours", cc, "closed", ptr(at(2026, 11, 13, 16, 0)), ptr(at(2026, 11, 16, 20, 0)), nil, bddQ[2:8], pointsOf(6, 6), 35, 0, 13.2, true)
	quiz(gi2, "Quiz d’entraînement — questions ouvertes", cc, "closed", ptr(at(2026, 10, 25, 8, 0)), ptr(at(2026, 11, 1, 8, 0)), limit(45), append(append([]uuid.UUID{}, bddQ[:6]...), bddQ[12]), pointsOf(7, 14), 31, 6, 9.6, false)
	quiz(gi2, "Contrôle continu 1", cc, "closed", ptr(at(2026, 10, 18, 9, 0)), ptr(at(2026, 10, 18, 11, 0)), limit(120), bddQ[:8], pointsOf(8, 10), 37, 0, 12.8, true)

	// assignment: a file-submission assignment (a manual column plus its
	// instructions); plan[i] describes member i (nil: no submission).
	type sub struct {
		at     time.Time
		rev    int
		grade  float64
		graded bool
	}
	assignment := func(c *uxClass, title string, cat *uuid.UUID, opens, closes time.Time, plan map[int]sub, body string) uuid.UUID {
		id := db.NewID()
		s.exec(`INSERT INTO assessments (id, org_id, class_id, category_id, kind, title, max_points, closes_at) VALUES ($1, $2, $3, $4, 'manual', $5, 20, $6)`, id, org, c.id, cat, title, closes)
		s.exec(`INSERT INTO assignments (assessment_id, org_id, class_id, body_md, opens_at, state) VALUES ($1, $2, $3, $4, $5, 'open')`, id, org, c.id, body, opens)
		for i, p := range plan {
			sid := db.NewID()
			s.exec(`INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, text_md, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)`,
				sid, org, c.id, id, c.members[i].id, p.rev, "Rapport et scripts joints.", p.at)
			for r := 1; r <= p.rev; r++ {
				s.exec(`INSERT INTO assignment_revisions (id, org_id, class_id, submission_id, rev, text_md, created_at) VALUES ($1, $2, $3, $4, $5, 'Rapport et scripts joints.', $6)`, db.NewID(), org, c.id, sid, r, p.at.Add(-time.Duration(p.rev-r)*24*time.Hour))
			}
			if p.graded {
				s.exec(`INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, $5, $6)`, id, c.members[i].id, org, c.id, p.grade, nadia)
			}
		}
		return id
	}
	// generated plans: n students submit (rotated from `from`), the first g are graded around mean.
	genPlan := func(total, from, n, g int, mean float64, opens, closes time.Time, lates int) map[int]sub {
		plan := map[int]sub{}
		vals := spread(max(g, 1), mean, 20, 0.25, 3.5, from)
		for k := 0; k < n; k++ {
			i := (from + k) % total
			p := sub{at: opens.Add(time.Duration(30+(k*977)%int(closes.Sub(opens).Minutes()-120)) * time.Minute), rev: 1 + k%5/4}
			if k < g {
				p.graded, p.grade = true, vals[k]
			}
			if k >= n-lates {
				p.at = closes.Add(time.Duration(40+k*50) * time.Minute)
			}
			plan[i] = p
		}
		return plan
	}
	// L3: Devoir 3 — Tri par tas is the Main artboard's (36 of 48, 12 to grade, due tomorrow 23:59).
	tomorrow := now.In(loc).AddDate(0, 0, 1)
	due3 := at(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 23, 59)
	assignment(l3, "Devoir 1 — Complexité", nil, at(2026, 9, 24, 8, 0), at(2026, 10, 15, 23, 59), genPlan(48, 0, 47, 47, 13.1, at(2026, 9, 24, 8, 0), at(2026, 10, 15, 23, 59), 0), "Analysez la complexité des algorithmes fournis.")
	assignment(l3, "Devoir 2 — Tri fusion", nil, at(2026, 10, 22, 8, 0), at(2026, 11, 5, 23, 59), genPlan(48, 3, 44, 44, 12.6, at(2026, 10, 22, 8, 0), at(2026, 11, 5, 23, 59), 0), "Implémentez le tri fusion et mesurez ses temps.")
	assignment(l3, "Devoir 3 — Tri par tas", nil, due3.AddDate(0, 0, -10), due3, genPlan(48, 5, 36, 24, 13.8, due3.AddDate(0, 0, -10), due3, 0), "Implémentez le tri par tas et comparez-le au tri fusion.")

	// GI2: Devoir 1 as drawn (28 of 38 handed in, 17 graded, mean 14,6, 3 late, 1 extension).
	d1open, d1due := at(2026, 10, 23, 8, 0), at(2026, 11, 6, 23, 59)
	plan := map[int]sub{
		0: {at(2026, 10, 24, 19, 4), 1, 17.75, true}, 1: {at(2026, 10, 24, 9, 24), 1, 17.25, true}, 2: {at(2026, 11, 1, 19, 46), 1, 13.5, true},
		3: {at(2026, 10, 29, 5, 31), 1, 18.25, true}, 4: {at(2026, 11, 3, 20, 30), 2, 13, true}, 5: {at(2026, 11, 1, 22, 13), 1, 0, false},
		7: {at(2026, 10, 27, 19, 2), 1, 0, false}, 8: {at(2026, 10, 24, 19, 58), 1, 12.5, true}, 10: {at(2026, 11, 7, 1, 51), 1, 0, false},
		11: {at(2026, 11, 2, 10, 0), 1, 0, false}, 12: {at(2026, 10, 31, 19, 17), 1, 8.25, true},
	}
	rest := []float64{15.5, 14.25, 16, 13.75, 15, 14.5, 15.75, 14, 15.25, 13.75}
	for k := 0; k < 17; k++ { // indices 13..29 submit: 10 graded, 7 waiting, the last 2 late
		i := 13 + k
		p := sub{at: d1open.Add(time.Duration(48+k*13) * time.Hour), rev: 1}
		if k < 10 {
			p.graded, p.grade = true, rest[k]
		}
		if k >= 15 {
			p.at = d1due.Add(time.Duration(2+k) * time.Hour)
		}
		plan[i] = p
	}
	d1 := assignment(gi2, "Devoir 1 — Plan de sauvegarde et de restauration", cc, d1open, d1due, plan, "Rédigez le plan de sauvegarde de la base `marrakech_transport` :\n\n- objectifs RPO/RTO proposés et justifiés ;\n- outils et fréquences (logique, physique, WAL) ;\n- emplacement et rétention des copies (règle 3-2-1) ;\n- procédure de restauration testée, commandes et durées mesurées.\n\n**À rendre :** un rapport de 3 à 5 pages (PDF ou Markdown) et vos scripts.")
	s.exec(`INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, $5, $6)`, d1, gi2.members[6].id, org, gi2.id, at(2026, 11, 16, 23, 59), nadia)
	// Devoir 2: open, 11 of 38 handed in, none graded.
	d2open, d2due := at(2026, 11, 10, 8, 0), at(2026, 11, 23, 23, 59)
	assignment(gi2, "Devoir 2 — Rapport d’optimisation d’une requête métier", cc, d2open, d2due, genPlan(38, 14, 11, 0, 0, d2open, at(2026, 11, 20, 12, 0), 0), "Optimisez une requête métier et justifiez vos choix avec `EXPLAIN ANALYZE`.")

	// Manual columns of the Notes artboard: a supervised test with its rattrapage, and the final exam (no grade yet).
	ds1 := db.NewID()
	s.exec(`INSERT INTO assessments (id, org_id, class_id, category_id, kind, title, max_points, closes_at) VALUES ($1, $2, $3, $4, 'manual', 'Devoir surveillé 1', 20, $5)`, ds1, org, gi2.id, cc, at(2026, 10, 30, 12, 0))
	setGrades(gi2, ds1, rangeIdx(0, 38, 38), spread(38, 11.72, 20, 0.25, 4, 9))
	ratt := db.NewID()
	s.exec(`INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, replaces_assessment_id) VALUES ($1, $2, $3, 'manual', 'Rattrapage — Devoir surveillé 1', 20, $4)`, ratt, org, gi2.id, ds1)
	setGrades(gi2, ratt, rangeIdx(2, 8, 38), spread(8, 10.78, 20, 0.25, 3, 4))
	s.exec(`INSERT INTO assessments (id, org_id, class_id, category_id, kind, title, max_points) VALUES ($1, $2, $3, $4, 'manual', 'Examen final', 20)`, db.NewID(), org, gi2.id, catID("Examen final"))

	// ---- Labs (the TP artboard).
	lab := func(kind, title, state string, opens, closes *time.Time, session *uuid.UUID, exercises int, column bool) (uuid.UUID, []uuid.UUID) {
		id := db.NewID()
		var closedAt *time.Time
		if state == "closed" {
			closedAt = closes
		}
		s.exec(`INSERT INTO labs (id, org_id, class_id, kind, title, body_md, session_id, opens_at, closes_at, state, closed_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			id, org, gi2.id, kind, title, "Consignes du TP.", session, opens, closes, state, closedAt)
		var exs []uuid.UUID
		for i := 0; i < exercises; i++ {
			eid := db.NewID()
			s.exec(`INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title, body_md) VALUES ($1, $2, $3, $4, $5, $6, $7)`, eid, org, gi2.id, id, i, fmt.Sprintf("Exercice %d", i+1), "Énoncé de l’exercice.")
			exs = append(exs, eid)
		}
		if column {
			s.exec(`INSERT INTO assessments (id, org_id, class_id, category_id, kind, title, max_points, lab_id) VALUES ($1, $2, $3, $4, 'manual', $5, 20, $6)`, db.NewID(), org, gi2.id, catID("Travaux pratiques"), title, id)
		}
		return id, exs
	}
	submit := func(lab uuid.UUID, exs []uuid.UUID, member, upto int, t time.Time) {
		for e := 0; e < upto; e++ {
			sid := db.NewID()
			s.exec(`INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, 1, 'Réponse.', $7, $7)`, sid, org, gi2.id, lab, exs[e], gi2.members[member].id, t)
			s.exec(`INSERT INTO lab_revisions (id, org_id, class_id, submission_id, rev, text_md, created_at) VALUES ($1, $2, $3, $4, 1, 'Réponse.', $5)`, db.NewID(), org, gi2.id, sid, t)
		}
	}
	tp1, tp1x := lab("normal", "TP1 — Installation, configuration et sécurisation d’une instance", "closed", ptr(at(2026, 10, 21, 8, 0)), ptr(at(2026, 11, 4, 23, 59)), nil, 3, true)
	for m := 0; m < 35; m++ {
		upto := 3
		if m >= 33 {
			upto = 1 + m%2 // 2 still in progress
		}
		submit(tp1, tp1x, m, upto, at(2026, 10, 25, 10, 0).Add(time.Duration(m)*3*time.Hour))
	}
	var tp1Col uuid.UUID
	if err := s.tx.QueryRow(s.ctx, `SELECT id FROM assessments WHERE lab_id = $1`, tp1).Scan(&tp1Col); err != nil {
		return err
	}
	setGrades(gi2, tp1Col, rangeIdx(0, 33, 38), spread(33, 12.02, 20, 0.25, 4, 2))
	tp2, _ := lab("live", "TP2 — Index et plans d’exécution", "draft", nil, nil, &liveSession, 4, false)
	_ = tp2
	tp3, tp3x := lab("normal", "TP3 — Diagnostic et optimisation de requêtes lentes", "open", ptr(at(2026, 11, 11, 8, 0)), ptr(at(2026, 11, 20, 23, 59)), nil, 3, false)
	for m := 0; m < 23; m++ { // 9 finished, 14 under way
		upto := 3
		if m >= 9 {
			upto = 1 + m%2
		}
		submit(tp3, tp3x, m, upto, at(2026, 11, 14, 9, 0).Add(time.Duration(m)*2*time.Hour))
	}
	lab("normal", "TP de synthèse", "draft", nil, nil, nil, 3, false)

	// ---- Discussion of L3 (the Discussion artboard).
	byName := map[string]uxMember{}
	for _, m := range l3.members {
		byName[m.name] = m
	}
	chan1 := db.NewID()
	s.exec(`INSERT INTO chat_channels (id, org_id, class_id, kind) VALUES ($1, $2, $3, 'class')`, chan1, org, l3.id)
	day := now.In(loc)
	today := func(h, m int) time.Time { // today at h:m, or yesterday when still to come
		t := at(day.Year(), day.Month(), day.Day(), h, m)
		if t.After(now) {
			t = t.AddDate(0, 0, -1)
		}
		return t
	}
	last := map[uuid.UUID]uuid.UUID{}
	msg := func(ch uuid.UUID, sender uuid.UUID, body string, t time.Time) uuid.UUID {
		id := db.NewID()
		s.exec(`INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, id, org, l3.id, ch, sender, uuid.NewString(), body, t)
		last[ch] = id
		return id
	}
	youssef := byName["Youssef Amrani"]
	prev := msg(chan1, byName["Imane Kettani"].account, "Le corrigé du TD2 est-il en ligne ?", today(9, 0).AddDate(0, 0, -1))
	msg(chan1, nadia, "Oui, dans Supports.", today(9, 5).AddDate(0, 0, -1))
	chan1Read := last[chan1]
	_ = prev
	msg(chan1, youssef.account, "Bonjour Madame, pour le tri fusion, pourquoi la complexité est en n log n et pas en n² ?", today(8, 12))
	flagged := msg(chan1, l3.members[3].account, "Moi aussi je n’ai pas compris le passage sur l’arbre de récursion", today(8, 14))
	msg(chan1, l3.members[8].account, "Merci de reprendre ce point en TD.", today(8, 16)) // the 4th unread message (deleted ones do not count)
	msg(chan1, nadia, "À chaque niveau de l’arbre on fait O(n) travail pour la fusion, et il y a log n niveaux :\n\nT(n) = 2·T(n/2) + O(n)\n= O(n log n)", today(8, 21))
	gone := msg(chan1, l3.members[4].account, "x", today(8, 23))
	s.exec(`UPDATE chat_messages SET body = '', deleted_at = $2, deleted_by = sender_id WHERE id = $1`, gone, today(8, 23))
	msg(chan1, youssef.account, "Ah d’accord, c’est beaucoup plus clair. Merci !", today(8, 24))
	s.exec(`UPDATE chat_channels SET last_message_id = $2 WHERE id = $1`, chan1, last[chan1])
	s.exec(`INSERT INTO chat_reads (channel_id, account_id, org_id, class_id, last_read_id) VALUES ($1, $2, $3, $4, $5)`, chan1, nadia, org, l3.id, chan1Read)
	s.exec(`INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, reason) VALUES ($1, $2, $3, $4, $5, 'Propos irrespectueux')`, uuid.New(), org, l3.id, flagged, byName["Hamza Mouline"].account)

	dm := func(with string, read bool, msgs ...[2]string) {
		m := byName[with]
		ch := db.NewID()
		s.exec(`INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES ($1, $2, $3, 'dm', $4)`, ch, org, l3.id, m.id)
		for i, x := range msgs {
			who := m.account
			if x[0] == "me" {
				who = nadia
			}
			var t time.Time
			switch with {
			case "Salma Bennani":
				t = today(7, 57+i)
			case "Hamza Mouline":
				t = today(18, 0).AddDate(0, 0, -1)
			case "Yasmine Alaoui":
				t = today(16, 0).AddDate(0, 0, -1+0*i).Add(time.Duration(i) * time.Minute)
			case "Omar Berrada":
				t = today(11, 0).AddDate(0, 0, -3)
			default:
				t = today(11, 0).AddDate(0, 0, -4).Add(time.Duration(i) * time.Minute)
			}
			msg(ch, who, x[1], t)
		}
		s.exec(`UPDATE chat_channels SET last_message_id = $2 WHERE id = $1`, ch, last[ch])
		if read {
			s.exec(`INSERT INTO chat_reads (channel_id, account_id, org_id, class_id, last_read_id) VALUES ($1, $2, $3, $4, $5)`, ch, nadia, org, l3.id, last[ch])
		}
	}
	dm("Salma Bennani", false, [2]string{"s", "Bonjour Madame, j’ai bien reçu la correction du Devoir 2."}, [2]string{"s", "Merci pour la correction !"})
	dm("Hamza Mouline", false, [2]string{"s", "Je serai absent jeudi, voici mon certificat"})
	dm("Yasmine Alaoui", true, [2]string{"s", "Puis-je passer vous voir pour le projet ?"}, [2]string{"me", "Oui, passez au bureau à 14 h"})
	dm("Omar Berrada", true, [2]string{"s", "Question sur le TP 5, la fonction insérer…"})
	dm("Imane Kettani", true, [2]string{"s", "Merci pour le rappel."}, [2]string{"me", "C’est noté, merci"})
	return nil
}
