package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/pdc-cheque-register-deposit-scheduler/internal/pdc"
)

// maxBodyBytes caps every request body; the interface never sends much.
const maxBodyBytes = 1 << 20

// Server wires the local web interface and the JSON API over one Store. It is
// all same-origin on the loopback address, with no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time // the clock entries are stamped with; tests replace it
}

func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/timeline", s.handleTimeline)
	s.mux.HandleFunc("GET /api/register.csv", s.handleCSV)
	s.mux.HandleFunc("POST /api/events", s.handleAppend)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	// Another site open in the same browser can POST a text/plain body with
	// no preflight; a foreign Origin must not be able to append (or void) an
	// entry on this register.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			writeError(w, http.StatusForbidden, fmt.Errorf("requests from another site are refused"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) today() pdc.Date {
	now := s.now()
	return pdc.NewDate(now.Year(), now.Month(), now.Day())
}

// asOf reads the as-of date; blank is today, taken at this request.
func (s *Server) asOf(r *http.Request) (pdc.Date, error) {
	d, err := pdc.ParseDate(r.URL.Query().Get("asOf"))
	if err != nil {
		return d, err
	}
	if d.Zero() {
		d = s.today()
	}
	return d, nil
}

// ---------- reads ----------

type alerts struct {
	DepositOverdue int      `json:"depositOverdue"`
	DepositToday   int      `json:"depositToday"`
	Awaiting       int      `json:"awaiting"`
	ShortAccounts  int      `json:"shortAccounts"`
	Unchecked      int      `json:"unchecked"`
	BounceDue      int      `json:"bounceDue"`
	BounceMissed   int      `json:"bounceMissed"`
	Lines          []string `json:"lines"`
}

type bounceRow struct {
	Cheque   pdc.ChequeView `json:"cheque"`
	Timeline pdc.Timeline   `json:"timeline"`
}

type stateResponse struct {
	Today         pdc.Date                      `json:"today"`
	AsOf          pdc.Date                      `json:"asOf"`
	DataFile      string                        `json:"dataFile"`
	Settings      pdc.Settings                  `json:"settings"`
	Params        pdc.Params                    `json:"params"`
	Figures       []pdc.Figure                  `json:"figures"`
	NoticeModes   map[pdc.Jurisdiction][]string `json:"noticeModes"`
	ClosedReasons []string                      `json:"closedReasons"`
	Cheques       []pdc.ChequeView              `json:"cheques"`
	Events        []pdc.Event                   `json:"events"`
	Calendar      []pdc.CalendarItem            `json:"calendar"`
	Cover         []pdc.AccountCover            `json:"cover"`
	Bounces       []bounceRow                   `json:"bounces"`
	Alerts        alerts                        `json:"alerts"`
	Accounts      []string                      `json:"accounts"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := stateResponse{Today: s.today(), AsOf: asOf, DataFile: s.store.Path(), Figures: pdc.Figures(),
		NoticeModes: pdc.NoticeModes, ClosedReasons: pdc.ClosedReasons, Bounces: []bounceRow{}, Accounts: []string{}}
	s.store.Read(func(reg *pdc.Register) {
		out.Settings, out.Params = reg.Settings, reg.Params
		out.Events = append([]pdc.Event{}, reg.Events...)
		out.Cheques = reg.Views()
		out.Calendar = pdc.Calendar(out.Cheques, reg.Params, reg.Settings, asOf)
		out.Cover = pdc.Cover(reg, out.Cheques, asOf)
		seen := map[string]bool{}
		for _, v := range out.Cheques {
			if v.Status != pdc.StatusVoided && v.Details.Account != "" && !seen[pdc.Key(v.Details.Account)] {
				seen[pdc.Key(v.Details.Account)] = true
				out.Accounts = append(out.Accounts, v.Details.Account)
			}
			if b := v.LatestBounce(); b != nil && v.Status != pdc.StatusVoided {
				out.Bounces = append(out.Bounces, bounceRow{Cheque: v, Timeline: pdc.BuildTimeline(v, *b, reg.Params, reg.Settings, asOf)})
			}
		}
	})
	a := &out.Alerts
	a.Lines = []string{}
	for _, it := range out.Calendar {
		switch {
		case it.Group == pdc.GroupOverdue && it.Direction == pdc.Received:
			a.DepositOverdue++
		case it.Group == pdc.GroupToday && it.Direction == pdc.Received:
			a.DepositToday++
		case it.Group == pdc.GroupAwaiting:
			a.Awaiting++
		}
	}
	for _, c := range out.Cover {
		switch c.Verdict {
		case pdc.CoverShort, pdc.CoverIfReceipts:
			a.ShortAccounts++
			a.Lines = append(a.Lines, c.Name+": "+c.Headline)
		case pdc.CoverUnchecked:
			a.Unchecked++
			a.Lines = append(a.Lines, c.Headline)
		}
	}
	for _, b := range out.Bounces {
		if b.Timeline.Settled {
			continue
		}
		for _, st := range b.Timeline.Steps {
			switch st.State {
			case pdc.StepSoon:
				a.BounceDue++
				a.Lines = append(a.Lines, fmt.Sprintf("Cheque %s from %s: %s %s.", b.Cheque.Details.ChequeNo, b.Cheque.Details.Party, st.Label, st.Date))
			case pdc.StepMissed:
				a.BounceMissed++
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type timelineResponse struct {
	Cheque   pdc.ChequeView `json:"cheque"`
	Timeline pdc.Timeline   `json:"timeline"`
	Sheet    pdc.Sheet      `json:"sheet"`
}

func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	id, bounce := r.URL.Query().Get("cheque"), r.URL.Query().Get("bounce")
	var out timelineResponse
	found := false
	s.store.Read(func(reg *pdc.Register) {
		v, ok := reg.View(id)
		if !ok {
			return
		}
		for _, b := range v.Bounces {
			if b.EventID == bounce || (bounce == "" && b.EventID == v.LatestBounce().EventID) {
				out.Cheque = v
				out.Timeline = pdc.BuildTimeline(v, b, reg.Params, reg.Settings, asOf)
				out.Sheet = pdc.Handoff(v, b, out.Timeline, reg.Settings)
				found = true
			}
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("no bounce %q recorded for cheque %q", bounce, id))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// No party, bank or cheque number goes into the file name.
	w.Header().Set("Content-Disposition", `attachment; filename="pdc-register.csv"`)
	s.store.Read(func(reg *pdc.Register) { _ = pdc.WriteCSV(w, reg.Views()) })
}

// ---------- writes ----------

type detailsRequest struct {
	Direction    pdc.Direction    `json:"direction"`
	Jurisdiction pdc.Jurisdiction `json:"jurisdiction"`
	Party        string           `json:"party"`
	Bank         string           `json:"bank"`
	Branch       string           `json:"branch"`
	ChequeNo     string           `json:"chequeNo"`
	Amount       string           `json:"amount"`
	ChequeDate   pdc.Date         `json:"chequeDate"`
	Account      string           `json:"account"`
	Note         string           `json:"note"`
}

// eventRequest is what the interface posts. Amounts arrive as the text the
// user typed and are parsed here, strictly, never by the browser.
type eventRequest struct {
	Kind           pdc.Kind         `json:"kind"`
	Cheque         string           `json:"cheque"`
	Target         string           `json:"target"`
	Date           pdc.Date         `json:"date"`
	Presented      pdc.Date         `json:"presented"`
	Details        *detailsRequest  `json:"details"`
	Account        string           `json:"account"`
	Amount         string           `json:"amount"`
	Jurisdiction   pdc.Jurisdiction `json:"jurisdiction"`
	Reason         string           `json:"reason"`
	Mode           string           `json:"mode"`
	Tracking       string           `json:"tracking"`
	Proof          string           `json:"proof"`
	Sworn          bool             `json:"sworn"`
	Note           string           `json:"note"`
	AllowDuplicate bool             `json:"allowDuplicate"`
}

func (in eventRequest) event() (pdc.Event, error) {
	ev := pdc.Event{Kind: in.Kind, Cheque: strings.TrimSpace(in.Cheque), Target: strings.TrimSpace(in.Target), Date: in.Date,
		Presented: in.Presented, Account: in.Account, Jurisdiction: in.Jurisdiction, Reason: in.Reason, Mode: in.Mode,
		Tracking: in.Tracking, Proof: in.Proof, Sworn: in.Sworn, Note: in.Note}
	if in.Details != nil {
		amount, err := pdc.ParseAmount(in.Details.Amount, false)
		if err != nil {
			return ev, err
		}
		d := in.Details
		ev.Details = &pdc.Details{Direction: d.Direction, Jurisdiction: d.Jurisdiction, Party: d.Party, Bank: d.Bank, Branch: d.Branch,
			ChequeNo: d.ChequeNo, Amount: amount, ChequeDate: d.ChequeDate, Account: d.Account, Note: d.Note}
	}
	if in.Kind == pdc.KindBalance || in.Kind == pdc.KindPaid {
		amount, err := pdc.ParseAmount(in.Amount, in.Kind == pdc.KindBalance)
		if err != nil {
			return ev, err
		}
		ev.Amount = amount
	}
	return ev, nil
}

func (s *Server) handleAppend(w http.ResponseWriter, r *http.Request) {
	var in eventRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ev, err := in.event()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved pdc.Event
	err = s.store.Write(func(reg *pdc.Register) error {
		var err error
		saved, err = reg.Append(ev, s.now(), in.AllowDuplicate)
		return err
	})
	var dup pdc.DuplicateError
	switch {
	case errors.As(err, &dup):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "duplicate": dup.Existing})
	case err != nil:
		writeError(w, http.StatusBadRequest, err)
	default:
		writeJSON(w, http.StatusOK, saved)
	}
}

type settingsRequest struct {
	Settings pdc.Settings `json:"settings"`
	Params   pdc.Params   `json:"params"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	in.Settings.Business = strings.TrimSpace(in.Settings.Business)
	if err := in.Settings.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := in.Params.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	known := map[string]bool{pdc.HolidaysKey: true}
	for _, f := range pdc.Figures() {
		known[f.Key] = true
	}
	for k := range in.Params.Confirmed {
		if !known[k] {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a figure this tool uses", k))
			return
		}
	}
	err := s.store.Write(func(reg *pdc.Register) error {
		reg.Settings = in.Settings
		reg.Params = in.Params.Tidy()
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"saved": "settings"})
}

func decodeBody(r *http.Request, out any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
