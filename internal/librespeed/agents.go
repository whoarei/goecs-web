package librespeed

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"goecs-web/internal/speedtestproto"
)

const (
	invitationTTL = 10 * time.Minute
	queueTTL      = 20 * time.Second
	cooldown      = 3 * time.Second
	maxDevices    = 128
	maxWaiting    = 64
)

// Only this projection may be serialized by the dashboard. Keep the
// redemption code, polling credential and IP out of API listings and disk.
type device struct {
	ID, Platform, Name, State string
	Started, Completed        int
	NextAt                    *time.Time `json:",omitempty"`
	RedeemBy                  *time.Time `json:",omitempty"`
	Last                      *Sample    `json:",omitempty"`
}
type agent struct {
	device
	code, key string
	receipt   *receipt
	bytes     int64
}

// Kept only in memory to acknowledge a lost response, never to resume a transfer.
type receipt struct {
	session, claim string
	ip             netip.Addr
	until          time.Time
	metrics        Metrics
}
type waiter struct {
	owner            *agent
	ticket, platform string
	ip               netip.Addr
	seen             time.Time
}
type queueView struct {
	ID, Name, Platform string
}

func validLabel(text string, limit int) bool {
	return utf8.RuneCountInString(text) <= limit && !strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) })
}

func planEnd(p speedtestproto.Plan, now time.Time) time.Time {
	if p.StartAt != nil && p.StartAt.After(now) {
		now = *p.StartAt
	}
	return now.Add(time.Second * time.Duration((p.Count-1)*p.IntervalSeconds+p.DownloadSeconds+p.UploadSeconds+6))
}

func preparePlan(opt *Options, now time.Time) string {
	p := &opt.Plan
	if *p == (speedtestproto.Plan{}) {
		*p = speedtestproto.Plan{Count: 1, IntervalSeconds: 900, DownloadSeconds: 8, UploadSeconds: 8}
	}
	p.Network = strings.TrimSpace(p.Network)
	if p.Count < 1 || p.Count > 1000 || p.DownloadSeconds < 3 || p.DownloadSeconds > 15 ||
		p.UploadSeconds < 3 || p.UploadSeconds > 15 || p.IntervalSeconds < 0 || p.IntervalSeconds > 86400 ||
		!validLabel(p.Network, 80) {
		return "invalidPlan"
	}
	if p.Count > 1 && (p.IntervalSeconds < p.DownloadSeconds+p.UploadSeconds+9 || (p.Count > 6 && p.IntervalSeconds < 100)) {
		return "invalidInterval"
	}
	if p.StartAt != nil && (p.StartAt.Before(now.Add(-time.Minute)) || p.StartAt.After(now.Add(24*time.Hour))) {
		return "invalidStart"
	}
	required := planEnd(*p, now).Sub(now)
	if opt.AutoDuration {
		// Reserve setup time before rounding up, even when the plan spans days.
		const setup = 30 * time.Minute
		hours := (required + setup + time.Hour - 1) / time.Hour
		opt.Minutes = int(hours) * 60
	} else if opt.Minutes > 0 && required > time.Duration(opt.Minutes)*time.Minute {
		return "shortWindow"
	}
	return ""
}

func (w *window) byCode(code string) *agent {
	for _, a := range w.agents {
		if matches(a.code, code) {
			return a
		}
	}
	return nil
}
func (w *window) byKey(key string) *agent {
	for _, a := range w.agents {
		if matches(a.key, key) {
			return a
		}
	}
	return nil
}

func (w *window) describe(st *status) {
	for _, a := range w.agents {
		st.Devices = append(st.Devices, a.device)
	}
	for _, q := range w.queue {
		v := queueView{Platform: q.platform}
		if q.owner != nil {
			v.Name = q.owner.Name
			v.ID = q.owner.ID
		}
		st.Queue = append(st.Queue, v)
	}
	if t := time.Until(w.readyAt); t > 0 {
		st.Cooldown = int((t + time.Second - 1) / time.Second)
	}
}

func (w *window) manage(action, id, name, platform string, background bool) (string, string) {
	name = strings.TrimSpace(name)
	if !validLabel(name, 48) {
		return "", "invalidName"
	}
	if action == "issue" {
		if !canBootstrap(w.cfg.origin, platform) {
			return "", "unsupported"
		}
		if len(w.agents) >= maxDevices {
			return "", "deviceLimit"
		}
		now := time.Now()
		if name == "" {
			name = fmt.Sprintf("%s-%02d", platform, len(w.agents)+1)
		}
		until := now.Add(invitationTTL)
		if !w.expires.IsZero() && w.expires.Before(until) {
			until = w.expires
		}
		a := &agent{device: device{ID: rand.Text(), Platform: platform, Name: name, State: "issued", RedeemBy: &until}, code: rand.Text()}
		w.agents = append(w.agents, a)
		return command(w.cfg.origin, platform, a.code, background), ""
	}
	for _, a := range w.agents {
		if a.ID != id {
			continue
		}
		if action == "revoke" {
			if a.code == "" && a.key == "" {
				return "", "changed"
			}
			w.stopAgent(a, "stopped")
			return "", ""
		}
		if action == "rename" {
			if name == "" {
				return "", "invalidName"
			}
			if err := w.history.rename(id, name); err != nil {
				return "", "history_error"
			}
			a.Name = name
			if a.Last != nil {
				copy := *a.Last
				copy.ClientName = name
				a.Last = &copy
			}
			w.historyRevision++
			return "", ""
		}
	}
	return "", "changed"
}

func (w *window) enroll(out http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	w.expire(now)
	a := w.byCode(bearer(r))
	if w.window != w || a == nil || a.State != "downloaded" {
		http.NotFound(out, r)
		return
	}
	next := now
	if w.Plan.StartAt != nil && w.Plan.StartAt.After(now) {
		next = *w.Plan.StartAt
	}
	a.code, a.key = "", rand.Text()
	a.State, a.NextAt, a.RedeemBy = "waiting", &next, nil
	sendJSON(out, http.StatusOK, speedtestproto.Enrollment{Key: a.key, Progress: w.progress(a, now), Plan: w.Plan})
}

func (w *window) progress(a *agent, now time.Time) speedtestproto.Progress {
	p := speedtestproto.Progress{
		ID: a.ID, Name: a.Name, State: a.State, Started: a.Started, Completed: a.Completed,
		Now: now, NextAt: a.NextAt, Bytes: a.bytes,
	}
	if !w.expires.IsZero() {
		p.ExpiresAt = &w.expires
	}
	if s := a.Last; s != nil {
		p.Last = &speedtestproto.Reading{At: s.At, Attempt: s.Attempt, Region: s.Region, Metrics: s.Metrics}
	}
	return p
}

// Reading progress never reserves a session, renews a queue slot or spends a round.
func (w *window) readProgress(out http.ResponseWriter, r *http.Request, ip netip.Addr) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	w.expire(now)
	a := w.byKey(bearer(r))
	if w.window != w || a == nil {
		http.Error(out, "expired", http.StatusGone)
		return
	}
	p := w.progress(a, now)
	p.Exit = lookup(w.cfg.regions, ip)
	sendJSON(out, http.StatusOK, p)
}

func sendJSON(out http.ResponseWriter, code int, value any) {
	out.Header().Set("Content-Type", "application/json")
	out.WriteHeader(code)
	json.NewEncoder(out).Encode(value)
}

func (w *window) stopAgent(a *agent, reason string) {
	for i, q := range w.queue {
		if q.owner == a {
			w.dequeue(i)
			break
		}
	}
	for id, s := range w.sessions {
		if s.owner == a {
			w.release(id, false, time.Now())
			break
		}
	}
	a.key, a.code, a.State, a.NextAt, a.RedeemBy = "", "", reason, nil, nil
	a.receipt = nil
}

// Caller holds mu. Slots are charged at admission even if a test is
// interrupted or the client submits a result that cannot be accepted.
func (w *window) release(id string, saved bool, now time.Time) {
	v := w.sessions[id]
	if v == nil {
		return
	}
	delete(w.sessions, id)
	v.cancel()
	if w.AutoQueue {
		w.readyAt = now.Add(cooldown)
	}
	a := v.owner
	if a == nil {
		return
	}
	if saved {
		a.Completed++
	}
	a.bytes += v.sent + v.received
	if a.Started >= w.Plan.Count {
		a.State = "done"
		if a.Completed < a.Started {
			a.State = "partial"
		}
		// A client that lost the final acknowledgement may still read its
		// result. start rejects any further grants for this device.
		a.NextAt = nil
	} else {
		next := v.start.Add(time.Duration(w.Plan.IntervalSeconds) * time.Second)
		a.State = "waiting"
		a.NextAt = &next
	}
}

func (w *window) expireAgents(now time.Time) {
	for i := len(w.queue) - 1; i >= 0; i-- {
		q := w.queue[i]
		if now.Sub(q.seen) > queueTTL {
			w.dequeue(i)
			if q.owner != nil {
				q.owner.State = "waiting"
			}
		}
	}
	for _, a := range w.agents {
		if a.receipt != nil && !now.Before(a.receipt.until) {
			a.receipt = nil
		}
		if a.RedeemBy != nil && !now.Before(*a.RedeemBy) {
			w.stopAgent(a, "expired")
		}
	}
}
