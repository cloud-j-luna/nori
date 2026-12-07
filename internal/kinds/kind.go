// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

// Package kinds declares each kind of object nori shows, such as actors and
// workers, with its columns, health, drills, navs, and actions, and the
// registry that checks those declarations fit together.
package kinds

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/cloud-j-luna/nori/internal/cluster"
	"github.com/cloud-j-luna/nori/internal/logs"
	"github.com/cloud-j-luna/nori/internal/termtext"
)

// Key identifies a row across refreshes. Scope is the atespace, the
// Kubernetes namespace, or empty for global kinds. Scope and Name are the
// server's raw strings, so two objects whose names display alike stay two
// rows; String is the form to show.
type Key struct {
	Kind  KindID
	Scope string
	Name  string
}

// String renders the key as scope/name, or the name alone for a global kind,
// sanitized for the terminal.
func (k Key) String() string {
	if k.Scope == "" {
		return termtext.Sanitize(k.Name)
	}
	return termtext.Sanitize(k.Scope + "/" + k.Name)
}

type Health int

const (
	Unknown Health = iota
	OK
	Idle
	Progressing
	Warning
	Failed
)

type Row struct {
	Key Key
	UID string
	// Version changes on every server-side mutation of the object.
	Version string
	obj     any
}

// object returns r's object as its kind's element type. It is the only type
// assertion on a row's object.
func object[T any](r Row) T { return r.obj.(T) }

// ActionState is one of NoAction, InFlight, or ActionFailed. Action names
// the action by its key, such as "ctrl+r".
type ActionState interface{ isActionState() }

type NoAction struct{}

type InFlight struct {
	Action string
}

type ActionFailed struct {
	Action string
	Err    error
}

func (NoAction) isActionState()     {}
func (InFlight) isActionState()     {}
func (ActionFailed) isActionState() {}

// Lookup is the read side of the store, so kinds can join across kinds
// without importing the store.
type Lookup interface {
	Rows(KindID) []Row
	// Fresh reports whether the kind has loaded and its last fetch succeeded.
	Fresh(KindID) bool
	ActionState(Key) ActionState
	// Settling returns the action that last succeeded on k while the rows of
	// kind in come from a fetch that started before it answered, so they may
	// not show its effect yet.
	Settling(k Key, in KindID) (string, bool)
}

// Ctx is what cells, health, previews, and summaries read besides their own
// object. Lookup is never nil; store.Ctx always sets it.
type Ctx struct {
	Now    time.Time
	Lookup Lookup
}

type ColumnID string

// Role marks a column the UI treats specially.
type Role int

const (
	RoleNone Role = iota
	// RoleName is the column the operator reads as the row's name: rows sort
	// by it and describe titles with it.
	RoleName
	// RoleHealth is the column colored by the row's Health.
	RoleHealth
	// RoleAtespace is the column that hides when the view is scoped to one
	// atespace, since every row would repeat the scope.
	RoleAtespace
)

type Column[T any] struct {
	ID    ColumnID
	Title string
	// Priority orders which columns hide first on narrow terminals; lower
	// hides first.
	Priority int
	Role     Role
	Cell     func(Ctx, T) string
}

// DrillSpec declares the child view Enter opens on a row of T. Only DrillTo
// and ScopeDrill build one; the zero DrillSpec declares no drill.
type DrillSpec[T any] struct {
	to    drillTarget
	label func(T) string
	match func(T, Row) bool
}

// drillTarget is the static part of a drill, which the registry checks: the
// target kind and the column of it the child view hides, since every
// matching row shares it, or for a scope drill only the target.
type drillTarget struct {
	ref   ref
	hide  ColumnID
	scope bool
}

// DrillTo opens the rows of target that match the selected row.
func DrillTo[T, U any](target Ref[U], hide ColumnID, label func(T) string, match func(T, U) bool) DrillSpec[T] {
	return DrillSpec[T]{
		to:    drillTarget{ref: target.erase(), hide: hide},
		label: label,
		match: func(o T, r Row) bool { return match(o, object[U](r)) },
	}
}

// ScopeDrill opens target scoped to the atespace the selected row names.
func ScopeDrill[T, U any](target Ref[U]) DrillSpec[T] {
	return DrillSpec[T]{to: drillTarget{ref: target.erase(), scope: true}}
}

// Drill is a DrillSpec bound to one row: rows of Target, either matching
// Match or, when Scope is set, in that atespace.
type Drill struct {
	Target KindID
	Label  string
	Scope  string
	Hide   ColumnID
	Match  func(Row) bool
}

type Nav[T any] struct {
	Key    string
	Title  string
	Target KindID
	// Go returns the scope and name of the row of Target to jump to, or a
	// reason why the jump is unavailable.
	Go func(T) (Key, string)
}

type Action[T any] struct {
	Key   string
	Title string
	// Doing replaces the health column's cell while the action runs, such as
	// "Resuming…". Done is the past tense for the status line.
	Doing string
	Done  string
	// Enabled returns false with the reason shown to the operator.
	Enabled func(T) (bool, string)
	// Input, when set, makes the confirm dialog take a line of text, which
	// Preview and Run receive. Without it they receive "".
	Input *Input[T]
	// Preview, when set, is what the confirm dialog shows before the action
	// runs, for the text typed so far. An empty Preview shows nothing.
	Preview func(Ctx, T, string) Preview
	// Run returns the object from the response and a note for the status
	// line when the call succeeded without doing anything, such as
	// "already running", or with something to add, such as a check it
	// could not make.
	Run func(context.Context, *cluster.Clients, T, string) (T, string, error)
}

// Input is the line of text an action's dialog takes before it runs.
type Input[T any] struct {
	// Label names the field, such as "replicas".
	Label string
	// Initial is the text the field starts with.
	Initial func(T) string
	// Check returns why the text cannot be confirmed, or "" when it can.
	Check func(T, string) string
}

// Def is a kind's typed definition. A Registry holds it erased as Kind.
type Def[T any] struct {
	ID KindID
	// Singular names one object of the kind, such as "actor".
	Singular string
	Title    string
	Aliases  []string
	Scoped   bool
	Backend  cluster.Backend
	// Key returns the object's scope and name. Row sets the kind.
	Key     func(T) Key
	UID     func(T) string
	Version func(T) string
	Columns []Column[T]
	Health  func(Ctx, T) Health
	List    func(context.Context, *cluster.Clients) ([]T, error)
	Drill   DrillSpec[T]
	Nav     []Nav[T]
	Actions []Action[T]
	// Logs, when set, names the actor whose log lines the logs view follows
	// from an object.
	Logs func(T) logs.Target
	// Summary, when set, is the kind's part of the header's second line.
	Summary func(Ctx, []T) []Segment
}

// Segment is one part of a kind's header summary. A segment with a Label
// starts a group, set apart from the one before; a segment without one
// continues the group after a space. The Label reads muted and the Value in
// its Tone.
type Segment struct {
	Label string
	Value string
	Tone  Tone
}

// Tone is how a segment's value is colored.
type Tone int

const (
	ToneText Tone = iota
	ToneMuted
)

// Verdict is a preview's judgement of whether the action should run. Warn
// still lets the operator confirm.
type Verdict int

const (
	VerdictUnknown Verdict = iota
	VerdictProceed
	VerdictWarn
)

// Preview is what an action's confirm dialog shows: a table whose first cell
// in each row is a label and whose other cells are values, then a verdict
// with its reason. Values align right, as numbers do, unless Words is set.
type Preview struct {
	Rows    [][]string
	Words   bool
	Verdict Verdict
	Reason  string
}

type ColumnInfo struct {
	ID       ColumnID
	Title    string
	Priority int
	Role     Role
}

// KeyInfo describes a nav or action key for the footer and help. Doing,
// Done, and Input are set only for actions; Input is the label of the
// action's text field, or empty when it takes none.
type KeyInfo struct {
	Key   string
	Title string
	Doing string
	Done  string
	Input string
}

// Kind is a Def with its element type erased, as a Registry holds it. The
// unexported functions close over the typed Def. Every display string a Kind
// returns that a server may have supplied is sanitized for the terminal;
// Describe sanitizes the object's strings before encoding. Keys, UIDs, and
// drill scopes stay raw, since they identify objects rather than show them.
type Kind struct {
	ID       KindID
	Singular string
	Title    string
	Aliases  []string
	Scoped   bool
	Backend  cluster.Backend
	Columns  []ColumnInfo
	Navs     []KeyInfo
	Actions  []KeyInfo
	// HasLogs reports whether the kind's objects have log lines to follow.
	HasLogs bool

	elem reflect.Type
	// missing names the required functions the Def left nil.
	missing []string
	drillTo drillTarget
	navTo   []KindID

	cells         func(Ctx, Row) []string
	health        func(Ctx, Row) Health
	list          func(context.Context, *cluster.Clients) ([]Row, error)
	drill         func(Row) (Drill, bool)
	nav           func(key string, r Row) (Key, string)
	actionEnabled func(key string, r Row) (bool, string)
	inputInitial  func(key string, r Row) string
	checkInput    func(key string, r Row, text string) string
	preview       func(ctx Ctx, key string, r Row, input string) (Preview, bool)
	summary       func(Ctx, []Row) []Segment
	runAction     func(ctx context.Context, c *cluster.Clients, key string, r Row, input string) (Row, string, error)
	logs          func(Row) logs.Target
}

// Cells renders every column of r. While an action runs on r, the health
// column shows the action's Doing text instead.
func (k Kind) Cells(ctx Ctx, r Row) []string { return k.cells(ctx, r) }

func (k Kind) Health(ctx Ctx, r Row) Health { return k.health(ctx, r) }

// List returns rows deduped by Key, keeping the last occurrence, since pages
// are read at different moments. A failure is translated for the kind's
// backend, as RunAction's is.
func (k Kind) List(ctx context.Context, c *cluster.Clients) ([]Row, error) { return k.list(ctx, c) }

// Describe renders r's object as YAML for the describe view.
func (k Kind) Describe(r Row) (string, error) { return render(r.obj) }

func (k Kind) Drill(r Row) (Drill, bool) { return k.drill(r) }

func (k Kind) Nav(key string, r Row) (Key, string) { return k.nav(key, r) }

// Action describes the action bound to key.
func (k Kind) Action(key string) (KeyInfo, bool) {
	for _, a := range k.Actions {
		if a.Key == key {
			return a, true
		}
	}
	return KeyInfo{}, false
}

func (k Kind) ActionEnabled(key string, r Row) (bool, string) { return k.actionEnabled(key, r) }

// InputInitial returns the text the action's field starts with on r, or ""
// for an action that takes none.
func (k Kind) InputInitial(key string, r Row) string { return k.inputInitial(key, r) }

// CheckInput returns why text cannot be confirmed for the action on r, or ""
// when it can. An action that takes no text accepts only "".
func (k Kind) CheckInput(key string, r Row, text string) string { return k.checkInput(key, r, text) }

// Preview returns what the confirm dialog of the action shows for the text
// typed so far. It reports false for an action without a preview, and when
// the preview is empty, as for text that does not check yet.
func (k Kind) Preview(ctx Ctx, key string, r Row, input string) (Preview, bool) {
	return k.preview(ctx, key, r, input)
}

// RunAction runs the action with the text the operator typed and returns
// the updated row built from the response object, with the action's note. A
// failure is translated for the kind's backend, so it matches
// cluster.ErrConflict on a conflict and reads as the backend's plain message
// otherwise. A response without its object is a failure, since the store
// would otherwise hold an empty row.
func (k Kind) RunAction(ctx context.Context, c *cluster.Clients, key string, r Row, input string) (Row, string, error) {
	return k.runAction(ctx, c, key, r, input)
}

// Logs returns the actor whose log lines r has, and false for a kind
// without logs.
func (k Kind) Logs(r Row) (logs.Target, bool) {
	if k.logs == nil {
		return logs.Target{}, false
	}
	return k.logs(r), true
}

// Summary returns the kind's part of the header summary over rows, or nil
// for a kind without one.
func (k Kind) Summary(ctx Ctx, rows []Row) []Segment { return k.summary(ctx, rows) }

// Row wraps o as a row of this kind.
func (d Def[T]) Row(o T) Row {
	k := d.Key(o)
	k.Kind = d.ID
	return Row{Key: k, UID: d.UID(o), Version: d.Version(o), obj: o}
}

func (d Def[T]) action(key string) (Action[T], bool) {
	for _, a := range d.Actions {
		if a.Key == key {
			return a, true
		}
	}
	return Action[T]{}, false
}

func (a Action[T]) info() KeyInfo {
	k := KeyInfo{Key: a.Key, Title: a.Title, Doing: a.Doing, Done: a.Done}
	if a.Input != nil {
		k.Input = a.Input.Label
	}
	return k
}

// Definition is a Def of any element type. Only Def implements it, so every
// Kind a registry holds was built by erase.
type Definition interface{ erase() Kind }

func (d Def[T]) erase() Kind {
	k := Kind{
		ID:       d.ID,
		Singular: d.Singular,
		Title:    d.Title,
		Aliases:  d.Aliases,
		Scoped:   d.Scoped,
		Backend:  d.Backend,
		Columns:  make([]ColumnInfo, len(d.Columns)),
		Navs:     make([]KeyInfo, len(d.Nav)),
		Actions:  make([]KeyInfo, len(d.Actions)),
		HasLogs:  d.Logs != nil,
		elem:     reflect.TypeFor[T](),
		missing:  d.missing(),
		drillTo:  d.Drill.to,
	}
	if d.Logs != nil {
		k.logs = func(r Row) logs.Target { return d.Logs(object[T](r)) }
	}
	for _, n := range d.Nav {
		k.navTo = append(k.navTo, n.Target)
	}
	for i, c := range d.Columns {
		k.Columns[i] = ColumnInfo{ID: c.ID, Title: c.Title, Priority: c.Priority, Role: c.Role}
	}
	for i, n := range d.Nav {
		k.Navs[i] = KeyInfo{Key: n.Key, Title: n.Title}
	}
	for i, a := range d.Actions {
		k.Actions[i] = a.info()
	}
	k.cells = func(ctx Ctx, r Row) []string {
		obj := object[T](r)
		doing := ""
		if f, ok := actionState(ctx, d.ID, r.Key).(InFlight); ok {
			a, _ := d.action(f.Action)
			doing = a.Doing
		}
		out := make([]string, len(d.Columns))
		for i, c := range d.Columns {
			out[i] = termtext.Sanitize(c.Cell(ctx, obj))
			if c.Role == RoleHealth && doing != "" {
				out[i] = doing
			}
		}
		return out
	}
	k.health = func(ctx Ctx, r Row) Health { return d.Health(ctx, object[T](r)) }
	k.list = func(ctx context.Context, c *cluster.Clients) ([]Row, error) {
		objs, err := d.List(ctx, c)
		if err != nil {
			return nil, cluster.Translate(d.Backend, err)
		}
		index := make(map[Key]int, len(objs))
		rows := make([]Row, 0, len(objs))
		for _, o := range objs {
			r := d.Row(o)
			if i, ok := index[r.Key]; ok {
				rows[i] = r
				continue
			}
			index[r.Key] = len(rows)
			rows = append(rows, r)
		}
		return rows, nil
	}
	k.drill = func(r Row) (Drill, bool) {
		s := d.Drill
		if s.to.ref.id == "" {
			return Drill{}, false
		}
		o := object[T](r)
		if s.to.scope {
			return Drill{Target: s.to.ref.id, Scope: d.Key(o).Name}, true
		}
		return Drill{Target: s.to.ref.id, Label: termtext.Sanitize(s.label(o)), Hide: s.to.hide, Match: func(r Row) bool { return s.match(o, r) }}, true
	}
	k.nav = func(key string, r Row) (Key, string) {
		for _, n := range d.Nav {
			if n.Key == key {
				to, reason := n.Go(object[T](r))
				if reason != "" {
					return Key{}, termtext.Sanitize(reason)
				}
				to.Kind = n.Target
				return to, ""
			}
		}
		return Key{}, "no " + key + " here"
	}
	k.actionEnabled = func(key string, r Row) (bool, string) {
		a, ok := d.action(key)
		if !ok {
			return false, "no " + key + " here"
		}
		ok, reason := a.Enabled(object[T](r))
		return ok, termtext.Sanitize(reason)
	}
	k.inputInitial = func(key string, r Row) string {
		a, ok := d.action(key)
		if !ok || a.Input == nil {
			return ""
		}
		return a.Input.Initial(object[T](r))
	}
	k.checkInput = func(key string, r Row, text string) string {
		a, ok := d.action(key)
		switch {
		case !ok:
			return "no " + key + " here"
		case a.Input == nil && text != "":
			return a.Title + " takes no text"
		case a.Input == nil:
			return ""
		}
		return termtext.Sanitize(a.Input.Check(object[T](r), text))
	}
	k.preview = func(ctx Ctx, key string, r Row, input string) (Preview, bool) {
		a, ok := d.action(key)
		if !ok || a.Preview == nil {
			return Preview{}, false
		}
		p := a.Preview(ctx, object[T](r), input)
		if len(p.Rows) == 0 && p.Reason == "" {
			return Preview{}, false
		}
		rows := make([][]string, len(p.Rows))
		for i, row := range p.Rows {
			rows[i] = make([]string, len(row))
			for j, cell := range row {
				rows[i][j] = termtext.Sanitize(cell)
			}
		}
		return Preview{Rows: rows, Words: p.Words, Verdict: p.Verdict, Reason: termtext.Sanitize(p.Reason)}, true
	}
	k.summary = func(ctx Ctx, rows []Row) []Segment {
		if d.Summary == nil {
			return nil
		}
		objs := make([]T, len(rows))
		for i, r := range rows {
			objs[i] = object[T](r)
		}
		segs := d.Summary(ctx, objs)
		for i, sg := range segs {
			segs[i].Label, segs[i].Value = termtext.Sanitize(sg.Label), termtext.Sanitize(sg.Value)
		}
		return segs
	}
	k.runAction = func(ctx context.Context, c *cluster.Clients, key string, r Row, input string) (Row, string, error) {
		a, ok := d.action(key)
		if !ok {
			return Row{}, "", fmt.Errorf("%s has no action %q", d.Title, key)
		}
		obj, note, err := a.Run(ctx, c, object[T](r), input)
		if err != nil {
			return Row{}, "", cluster.Translate(d.Backend, err)
		}
		if reflect.ValueOf(&obj).Elem().IsZero() {
			return Row{}, "", fmt.Errorf("%s answered without the %s", d.Backend, d.Singular)
		}
		return d.Row(obj), termtext.Sanitize(note), nil
	}
	return k
}

func (d Def[T]) missing() []string {
	var out []string
	need := func(ok bool, what string) {
		if !ok {
			out = append(out, what)
		}
	}
	need(d.Key != nil, "Key")
	need(d.UID != nil, "UID")
	need(d.Version != nil, "Version")
	need(d.List != nil, "List")
	need(d.Health != nil, "Health")
	for _, c := range d.Columns {
		need(c.Cell != nil, fmt.Sprintf("column %s Cell", c.Title))
	}
	for _, a := range d.Actions {
		need(a.Enabled != nil, fmt.Sprintf("action %s Enabled", a.Key))
		need(a.Run != nil, fmt.Sprintf("action %s Run", a.Key))
		if a.Input != nil {
			need(a.Input.Label != "", fmt.Sprintf("action %s Input Label", a.Key))
			need(a.Input.Initial != nil, fmt.Sprintf("action %s Input Initial", a.Key))
			need(a.Input.Check != nil, fmt.Sprintf("action %s Input Check", a.Key))
		}
	}
	for _, n := range d.Nav {
		need(n.Go != nil, fmt.Sprintf("nav %s Go", n.Key))
	}
	return out
}
