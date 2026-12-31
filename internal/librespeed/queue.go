package librespeed

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"goecs-web/internal/speedtestproto"
)

func (w *window) dequeue(i int) { w.queue = slices.Delete(w.queue, i, i+1) }

func (w *window) waiting(ip netip.Addr, key string) (int, *waiter) {
	for i, q := range w.queue {
		if matches(q.ticket, key) && q.ip == ip {
			return i, q
		}
	}
	return -1, nil
}

func (w *window) leave(out http.ResponseWriter, r *http.Request, ip netip.Addr) {
	w.mu.Lock()
	defer w.mu.Unlock()
	key := bearer(r)
	if a := w.byKey(key); a != nil {
		// A client leaving the queue is not an administrator revoking a plan.
		for i, q := range w.queue {
			if q.owner == a && q.ip == ip {
				w.dequeue(i)
				a.State = "waiting"
				break
			}
		}
	} else if i, q := w.waiting(ip, key); q != nil {
		w.dequeue(i)
	}
	out.WriteHeader(http.StatusNoContent)
}

func (w *window) start(out http.ResponseWriter, r *http.Request, ip netip.Addr) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	w.expire(now)
	if w.window != w {
		http.Error(out, "expired", 410)
		return
	}
	key := bearer(r)
	var owner *agent
	var q *waiter
	pos := -1
	kind := r.Header.Get("X-Goecs-Test")
	if r.URL.Path == "/test/start" {
		if !matches(key, w.secret) {
			http.NotFound(out, r)
			return
		}
		if kind != "web" && kind != "cli" {
			kind = ""
		} // older, non-polling clients
	} else if a := w.byKey(key); a != nil {
		owner = a
		if a.State == "running" {
			// Lost admission response. Re-issue only the original, unused
			// session to the same plan, round and source, without extending it.
			for id, v := range w.sessions {
				if v.owner == a && v.ip == ip && v.pings == 0 && v.connections == 0 && v.sent == 0 && v.received == 0 &&
					matches(v.claim, r.Header.Get("X-Goecs-Claim")) {
					w.grant(out, r, id, v)
					return
				}
			}
			http.Error(out, "active", 409)
			return
		}
		if a.Started >= w.Plan.Count {
			http.Error(out, "finished", http.StatusGone)
			return
		}
		if a.NextAt != nil && now.Before(*a.NextAt) {
			sendJSON(out, 202, speedtestproto.Reply{State: "waiting", WaitMS: int(max(100, a.NextAt.Sub(now).Milliseconds()))})
			return
		}
		kind = a.Platform
		for i, v := range w.queue {
			if v.owner == owner {
				if v.ip != ip {
					// The old slot is bound to its source. Rejoin at the tail.
					w.dequeue(i)
					a.State = "waiting"
					break
				}
				pos, q = i, v
				break
			}
		}
	} else {
		pos, q = w.waiting(ip, key)
		if q == nil || q.owner != nil {
			http.Error(out, "expired", 410)
			return
		}
		kind = q.platform
	}

	source := ip
	if ip.Is6() {
		source = netip.PrefixFrom(ip, 64).Masked().Addr()
	}
	times := w.starts[source]
	if len(times) >= 6 || len(w.starts) >= 4096 && len(times) == 0 {
		if pos >= 0 {
			w.dequeue(pos)
		}
		if owner != nil && w.AutoQueue {
			owner.State = "waiting"
			sendJSON(out, 202, speedtestproto.Reply{State: "limited", WaitMS: 10000})
		} else {
			http.Error(out, "limited", 429)
		}
		return
	}
	// A later arrival cannot steal a slot between two polls by the head.
	busy := w.busy || len(w.sessions) >= w.Clients || now.Before(w.readyAt) || (len(w.queue) > 0 && pos != 0)
	for _, v := range w.sessions {
		if v.ip == ip {
			busy = true
			break
		}
	}
	if busy {
		if !w.AutoQueue || kind == "" {
			http.Error(out, "busy", 409)
			return
		}
		if q == nil {
			if len(w.queue) >= maxWaiting {
				http.Error(out, "limited", 429)
				return
			}
			if owner == nil {
				count := 0
				for _, other := range w.queue {
					if other.ip == ip && other.owner == nil {
						count++
					}
				}
				if count >= 4 {
					http.Error(out, "limited", 429)
					return
				}
			}
			q = &waiter{ip: ip, platform: kind, owner: owner}
			if owner == nil {
				q.ticket = rand.Text()
			} else {
				owner.State = "queued"
			}
			pos = len(w.queue)
			w.queue = append(w.queue, q)
		}
		q.seen = now
		sendJSON(out, 202, speedtestproto.Reply{State: "queued", Position: pos + 1, WaitMS: 1000, Ticket: q.ticket})
		return
	}
	if pos >= 0 {
		w.dequeue(pos)
	}
	w.starts[source] = append(times, now)
	id := rand.Text()
	ctx, cancel := context.WithTimeout(w.ctx, sessionTTL)
	v := &session{ctx: ctx, cancel: cancel, ip: ip, start: now, owner: owner, platform: kind}
	if kind != "" {
		v.algorithm = speedtestproto.Algorithm
	}
	w.sessions[id] = v
	if owner != nil {
		if claim := r.Header.Get("X-Goecs-Claim"); len(claim) >= 16 && len(claim) <= 128 {
			v.claim = claim
		}
		owner.Started++
		owner.State = "running"
		owner.NextAt = nil
	}
	w.grant(out, r, id, v)
}

func (w *window) grant(out http.ResponseWriter, r *http.Request, id string, v *session) {
	params := speedtestproto.Settings(w.Plan.DownloadSeconds, w.Plan.UploadSeconds)
	answer := speedtestproto.Reply{Region: lookup(w.cfg.regions, v.ip), State: "running", Profile: &params, Algorithm: v.algorithm}
	if v.owner != nil {
		answer.Attempt = v.owner.Started
	}
	left := max(1, int(time.Until(v.start.Add(sessionTTL)).Seconds()+.999))
	http.SetCookie(out, &http.Cookie{Name: "ls_session", Value: id, Path: "/test/", HttpOnly: true, Secure: r.TLS != nil || w.cfg.proxy.IsValid(), MaxAge: left, SameSite: http.SameSiteStrictMode})
	sendJSON(out, 200, answer)
}
