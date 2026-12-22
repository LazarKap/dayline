// Package store is the SQLite file behind dayline: items, corrections and the actions that change them.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Item struct {
	ID       int64  `json:"id,omitempty"`
	Day      string `json:"day,omitempty"`
	Source   string `json:"source"`
	Kind     string `json:"kind"` // ask | moved | fyi
	Goal     string `json:"goal,omitempty"`
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	Who      string `json:"who,omitempty"`
	URL      string `json:"url,omitempty"`
	Ref      string `json:"ref,omitempty"`
	State    string `json:"state,omitempty"`
	FocusDay string `json:"focus_day,omitempty"`
	Due      string `json:"due,omitempty"`      // YYYY-MM-DD: from that day on it sits in Today by itself
	Promised bool   `json:"promised,omitempty"` // owed to someone: waits under Promised instead of Later
	ClosedAt string `json:"closed_at,omitempty"`
	Focus    bool   `json:"focus,omitempty"` // input only: put it in today's focus
}

// Action is one change to the list; the TUI, the AI and agents all go through it.
type Action struct {
	Op     string         `json:"op"` // done drop reopen focus unfocus update create
	ID     int64          `json:"id,omitempty"`
	Fields map[string]any `json:"fields,omitempty"`
}

type Correction struct {
	ID        int64    `json:"id"`
	ItemID    int64    `json:"item_id"`
	ItemTitle string   `json:"item_title"`
	ItemGoal  string   `json:"item_goal,omitempty"`
	Text      string   `json:"text"`
	Status    string   `json:"status"` // pending | applied | failed
	Reply     string   `json:"reply,omitempty"`
	Actions   []string `json:"actions"`
	Facts     []string `json:"facts"`
	By        string   `json:"by,omitempty"`
}

type Goal struct {
	Name  string `json:"goal"`
	Items []Item `json:"items"`
}

type View struct {
	Day         string       `json:"day"`
	Today       []Item       `json:"today"`
	Goals       []Goal       `json:"goals"`
	Promised    []Item       `json:"promised"`
	Later       []Item       `json:"later"`
	FYI         []Item       `json:"fyi"`
	Inbox       []Item       `json:"inbox"` // new and not yet placed by the person, newest first
	Done        []Item       `json:"done"`  // the last ones closed, newest first, so a slip can be put back
	Closed      int          `json:"closed"`
	Corrections []Correction `json:"corrections"`
}

// Reply is what the AI, or an agent, sends back for a correction.
type Reply struct {
	Reply   string   `json:"reply"`
	Actions []Action `json:"actions"`
	Facts   []string `json:"facts"`
	By      string   `json:"by,omitempty"`
}

// AIFunc turns a correction into changes; nil means none is configured.
type AIFunc func(payload any) (Reply, error)

type querier interface {
	Exec(string, ...any) (sql.Result, error)
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

type Store struct{ db *sql.DB }

const schema = `
create table if not exists items(
	id integer primary key, day text not null, source text not null,
	kind text not null check(kind in ('ask','moved','fyi')),
	goal text, title text not null, body text, who text, url text, ref text,
	state text not null default 'open' check(state in ('open','done','dropped')),
	created_at text not null default current_timestamp, focus_day text, due text,
	promised integer not null default 0, closed_at text, triaged integer not null default 1, unique(source, ref));
create table if not exists corrections(
	id integer primary key, item_id integer not null references items(id), text text not null,
	status text not null default 'pending' check(status in ('pending','applied','failed')),
	reply text, actions text, facts text, by text, synced integer not null default 0,
	created_at text not null default current_timestamp, applied_at text);`

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("pragma busy_timeout=5000;" + schema); err != nil {
		return nil, err
	}
	for _, col := range []string{"due text", "promised integer not null default 0", "closed_at text",
		"triaged integer not null default 1"} { // every row from before the inbox counts as triaged
		db.Exec("alter table items add column " + col) // a file from before these columns gains them; otherwise it fails, harmlessly
	}
	return &Store{db}, nil
}

func (s *Store) tx(f func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := f(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

var kinds = map[string]bool{"ask": true, "moved": true, "fyi": true}

func badDue(due string) bool {
	_, err := time.Parse("2006-01-02", due)
	return due != "" && err != nil
}

// upsert: a re-sent item (same source and ref) keeps its first day, its state and whether it was triaged; text is refreshed.
func upsert(q querier, items []Item, today string, triaged bool) error {
	for _, it := range items {
		if !kinds[it.Kind] || it.Title == "" || it.Source == "" {
			return fmt.Errorf("bad item (need source, title, kind ask|moved|fyi): %+v", it)
		}
		if badDue(it.Due) {
			return fmt.Errorf("bad due date %q (need YYYY-MM-DD)", it.Due)
		}
		day, focus := it.Day, ""
		if day == "" {
			day = today
		}
		if it.Focus {
			focus = today
		}
		_, err := q.Exec(`insert into items(day, source, kind, goal, title, body, who, url, ref, focus_day, due, promised, triaged)
			values(?,?,?,nullif(?,''),?,nullif(?,''),nullif(?,''),nullif(?,''),nullif(?,''),nullif(?,''),nullif(?,''),?,?)
			on conflict(source, ref) do update set kind=excluded.kind, goal=excluded.goal, title=excluded.title,
			body=excluded.body, who=excluded.who, url=excluded.url, focus_day=coalesce(excluded.focus_day, focus_day),
			due=coalesce(excluded.due, due), promised=max(promised, excluded.promised)`,
			day, it.Source, it.Kind, it.Goal, it.Title, it.Body, it.Who, it.URL, it.Ref, focus, it.Due, it.Promised,
			triaged || it.Kind == "moved") // a goal movement is on the first screen already
		if err != nil {
			return err
		}
	}
	return nil
}

const cols = `id, day, source, kind, coalesce(goal,''), title, coalesce(body,''), coalesce(who,''),
	coalesce(url,''), coalesce(ref,''), state, coalesce(focus_day,''), coalesce(due,''), promised, coalesce(closed_at,'')`

func items(q querier, where string, args ...any) ([]Item, error) {
	if !strings.Contains(where, " order by ") {
		where += " order by goal is null, goal, day, id"
	}
	rows, err := q.Query("select "+cols+" from items where "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Day, &it.Source, &it.Kind, &it.Goal, &it.Title, &it.Body, &it.Who,
			&it.URL, &it.Ref, &it.State, &it.FocusDay, &it.Due, &it.Promised, &it.ClosedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

var editable = []string{"kind", "goal", "title", "body", "who", "url", "due", "promised"}

func act(q querier, actions []Action, today string) ([]string, error) {
	done := []string{}
	for _, a := range actions {
		if a.Op == "create" {
			var it Item
			b, _ := json.Marshal(a.Fields)
			if err := json.Unmarshal(b, &it); err != nil {
				return nil, fmt.Errorf("bad create: %v", err)
			}
			if it.Source == "" {
				it.Source = "correction"
			}
			if err := upsert(q, []Item{it}, today, true); err != nil {
				return nil, err
			}
			done = append(done, "created: "+it.Title)
			continue
		}
		var title string
		if err := q.QueryRow("select title from items where id=?", a.ID).Scan(&title); err != nil {
			return nil, fmt.Errorf("no item %d", a.ID)
		}
		var err error
		switch a.Op {
		case "done", "drop", "reopen":
			state := map[string]string{"done": "done", "drop": "dropped", "reopen": "open"}[a.Op]
			_, err = q.Exec(`update items set state=?, closed_at=case when ?='open' then null else datetime('now','localtime') end
				where id=?`, state, state, a.ID)
		case "focus":
			_, err = q.Exec("update items set focus_day=? where id=?", today, a.ID)
		case "unfocus":
			_, err = q.Exec("update items set focus_day=null where id=?", a.ID)
		case "update":
			var sets []string
			var args []any
			for _, k := range editable {
				if v, ok := a.Fields[k]; ok {
					if k == "kind" && !kinds[fmt.Sprint(v)] {
						return nil, fmt.Errorf("bad kind: %v", v)
					}
					if k == "due" && badDue(fmt.Sprint(v)) {
						return nil, fmt.Errorf("bad due date %q (need YYYY-MM-DD)", v)
					}
					if k == "promised" {
						v = v == true
					} else if v == "" && k != "title" {
						v = nil // an emptied field is stored as no value
					}
					sets, args = append(sets, k+"=?"), append(args, v)
				}
			}
			if len(sets) == 0 {
				return nil, fmt.Errorf("update #%d changes nothing", a.ID)
			}
			_, err = q.Exec("update items set "+strings.Join(sets, ", ")+" where id=?", append(args, a.ID)...)
		default:
			return nil, fmt.Errorf("unknown op: %q", a.Op)
		}
		if err == nil { // whatever was done to it, the person or an agent has placed it
			_, err = q.Exec("update items set triaged=1 where id=?", a.ID)
		}
		if err != nil {
			return nil, err
		}
		done = append(done, fmt.Sprintf("%s #%d: %s", a.Op, a.ID, title))
	}
	return done, nil
}

// Add stores items the person made: they are where he put them.
func (s *Store) Add(list []Item, today string) error {
	return s.tx(func(tx *sql.Tx) error { return upsert(tx, list, today, true) })
}

// Collect stores items an agent found: new ones wait in the inbox until the person places them.
func (s *Store) Collect(list []Item, today string) error {
	return s.tx(func(tx *sql.Tx) error { return upsert(tx, list, today, false) })
}

const inToday = "(coalesce(focus_day,'')=? or (coalesce(due,'')<>'' and due<=?))"

// MaxFocus is how many asks Today holds.
const MaxFocus = 5

// Triage places an inbox item: focus, later, promised, fyi, drop or done.
func (s *Store) Triage(id int64, choice, today string) error {
	set := func(fields map[string]any, op string) []Action {
		return []Action{{Op: "update", ID: id, Fields: fields}, {Op: op, ID: id}}
	}
	var actions []Action
	switch choice {
	case "focus":
		actions = set(map[string]any{"kind": "ask"}, "focus")
	case "later":
		actions = set(map[string]any{"kind": "ask", "promised": false}, "unfocus")
	case "promised":
		actions = set(map[string]any{"kind": "ask", "promised": true}, "unfocus")
	case "fyi":
		actions = set(map[string]any{"kind": "fyi"}, "unfocus")
	case "drop", "done":
		actions = []Action{{Op: choice, ID: id}}
	default:
		return fmt.Errorf("unknown choice %q (focus, later, promised, fyi, drop, done)", choice)
	}
	return s.tx(func(tx *sql.Tx) error {
		if choice == "focus" {
			var n int
			if err := tx.QueryRow("select count(*) from items where state='open' and kind='ask' and id<>? and "+inToday,
				id, today, today).Scan(&n); err != nil {
				return err
			}
			if n >= MaxFocus {
				return fmt.Errorf("Today already holds %d. Choose later or promised, or take one out of Today first.", n)
			}
		}
		_, err := act(tx, actions, today)
		return err
	})
}

func (s *Store) Act(actions []Action, today string) (done []string, err error) {
	err = s.tx(func(tx *sql.Tx) error { done, err = act(tx, actions, today); return err })
	return
}

// Day is the screen: focus items, one group per goal, the folded rest, recent corrections.
// Everything open stays until it is closed: items from earlier days carry over, and only the focus expires.
// An ask is in Today when it is in that day's focus or its due date has come.
func (s *Store) Day(day string) (v View, err error) {
	v.Day, v.Promised, v.Later = day, []Item{}, []Item{}
	if v.Today, err = items(s.db, "state='open' and kind='ask' and "+inToday, day, day); err != nil {
		return
	}
	rest, err := items(s.db, "state='open' and kind='ask' and day<=? and not "+inToday, day, day, day)
	if err != nil {
		return
	}
	for _, it := range rest {
		if it.Promised {
			v.Promised = append(v.Promised, it)
		} else {
			v.Later = append(v.Later, it)
		}
	}
	sort.SliceStable(v.Promised, func(i, j int) bool { // soonest due first, undated last
		a, b := v.Promised[i].Due, v.Promised[j].Due
		return a != "" && (b == "" || a < b)
	})
	if v.FYI, err = items(s.db, "state='open' and kind='fyi' and day<=?", day); err != nil {
		return
	}
	moved, err := items(s.db, "state='open' and kind='moved' and day<=?", day)
	if err != nil {
		return
	}
	v.Goals = []Goal{}
	for _, it := range moved {
		name := it.Goal
		if name == "" {
			name = "other"
		}
		if n := len(v.Goals); n == 0 || v.Goals[n-1].Name != name {
			v.Goals = append(v.Goals, Goal{Name: name})
		}
		g := &v.Goals[len(v.Goals)-1]
		g.Items = append(g.Items, it)
	}
	if v.Inbox, err = items(s.db, "state='open' and triaged=0 and day<=? order by id desc", day); err != nil {
		return
	}
	if v.Done, err = items(s.db, "state<>'open' order by closed_at is null, closed_at desc, id desc limit 20"); err != nil {
		return
	}
	if err = s.db.QueryRow("select count(*) from items where state<>'open'").Scan(&v.Closed); err != nil {
		return
	}
	v.Corrections, err = s.Corrections("", "order by c.id desc limit 30")
	return
}

// Corrections lists them; filter is "", "pending" or "unsynced" (applied, facts not yet saved by an agent).
func (s *Store) Corrections(filter, tail string) ([]Correction, error) {
	where := ""
	switch filter {
	case "pending":
		where = "where c.status='pending'"
	case "unsynced":
		where = "where c.status='applied' and c.synced=0"
	}
	if tail == "" {
		tail = "order by c.id"
	}
	rows, err := s.db.Query(`select c.id, c.item_id, i.title, coalesce(i.goal,''), c.text, c.status, coalesce(c.reply,''),
		coalesce(c.actions,'[]'), coalesce(c.facts,'[]'), coalesce(c.by,'')
		from corrections c join items i on i.id=c.item_id ` + where + " " + tail)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Correction{}
	for rows.Next() {
		var c Correction
		var actions, facts string
		if err := rows.Scan(&c.ID, &c.ItemID, &c.ItemTitle, &c.ItemGoal, &c.Text, &c.Status, &c.Reply, &actions, &facts, &c.By); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(actions), &c.Actions)
		json.Unmarshal([]byte(facts), &c.Facts)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Resolve applies a correction's actions and records the answer; nothing changes if any action is bad.
func (s *Store) Resolve(id int64, r Reply, today string) error {
	return s.tx(func(tx *sql.Tx) error {
		done, err := act(tx, r.Actions, today)
		if err != nil {
			return err
		}
		if r.Facts == nil {
			r.Facts = []string{}
		}
		if r.By == "" {
			r.By = "agent"
		}
		a, _ := json.Marshal(done)
		f, _ := json.Marshal(r.Facts)
		res, err := tx.Exec(`update corrections set status='applied', reply=?, actions=?, facts=?, by=?,
			applied_at=current_timestamp where id=?`, r.Reply, string(a), string(f), r.By, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("no correction %d", id)
		}
		return nil
	})
}

// Correct stores what the person said. With an AI it is applied at once; without, it waits for an agent.
func (s *Store) Correct(itemID int64, text, today string, ai AIFunc) (Correction, error) {
	text = strings.TrimSpace(text)
	found, err := items(s.db, "id=?", itemID)
	if err != nil || len(found) == 0 || text == "" {
		return Correction{}, errors.New("need an existing item and a text")
	}
	res, err := s.db.Exec("insert into corrections(item_id, text) values(?,?)", itemID, text)
	if err != nil {
		return Correction{}, err
	}
	id, _ := res.LastInsertId()
	if ai != nil {
		open, _ := items(s.db, "state='open' and day<=?", today)
		slim := []map[string]any{}
		for _, it := range open {
			slim = append(slim, map[string]any{"id": it.ID, "kind": it.Kind, "goal": it.Goal, "title": it.Title, "day": it.Day, "focus_day": it.FocusDay, "due": it.Due, "promised": it.Promised})
		}
		r, err := ai(map[string]any{"today": today, "corrected_item": found[0], "correction": text, "open_items": slim})
		if err == nil {
			r.By = "ai"
			err = s.Resolve(id, r, today)
		}
		if err != nil { // the correction is kept, and an agent can still apply it
			s.db.Exec("update corrections set status='failed', reply=? where id=?", "AI step failed: "+err.Error(), id)
		}
	}
	list, err := s.Corrections("", fmt.Sprintf("where c.id=%d", id))
	if err != nil || len(list) == 0 {
		return Correction{}, fmt.Errorf("correction %d not found: %v", id, err)
	}
	return list[0], nil
}

func (s *Store) Synced(ids []int64) error {
	for _, id := range ids {
		if _, err := s.db.Exec("update corrections set synced=1 where id=?", id); err != nil {
			return err
		}
	}
	return nil
}

// Today is the local date as YYYY-MM-DD.
func Today() string { return time.Now().Format("2006-01-02") }
