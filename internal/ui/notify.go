package ui

import (
	"strings"

	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/i18n"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/settings"
)

// tellEnded tells once that the queue came to rest, when Keepin's window is
// not the one in use: a paste of twenty links is one notification, not
// twenty. A job that failed or waits on the user is part of it.
func (m *Model) tellEnded() {
	if len(m.ended) == 0 {
		return
	}
	now := map[int]jobs.State{}
	for _, j := range m.jobs.Peek() {
		if j.State.Busy() || j.State == jobs.Waiting || j.State == jobs.WaitingNetwork {
			return // more to come
		}
		if tool := components.Name(j.Tool); j.State == jobs.WaitingTool && (m.starting[tool] || installing(m.comps.Peek()[tool])) {
			return // goes on by itself once its component is there
		}
		now[j.ID] = j.State
	}
	var done, failed, ask int
	var one jobs.Job
	for _, j := range m.ended {
		switch st := now[j.ID]; {
		case st != j.State: // acted on, or taken off, since
			continue
		case st == jobs.Done:
			done++
		case st == jobs.Failed:
			failed++
		default:
			ask++
		}
		one = j
	}
	m.ended = nil
	total := done + failed + ask
	if total == 0 || m.d.Notify == nil || !m.notify.Peek() || m.d.Focused != nil && m.d.Focused() {
		return
	}
	if total == 1 {
		title := "notify.done"
		if failed == 1 {
			title = "notify.failed"
		} else if ask == 1 {
			title = "notify.ask"
		}
		m.d.Notify(m.now(title), jobName(one), one.Key)
		return
	}
	l := m.lang.Peek()
	var parts []string
	for _, p := range []struct {
		key string
		n   int
	}{{"queue.done.count", done}, {"notify.failed.count", failed}, {"queue.attention", ask}} {
		if p.n > 0 {
			parts = append(parts, i18n.F(l, p.key, p.n))
		}
	}
	m.d.Notify(m.now("notify.queue"), strings.Join(parts, " · "), "")
}

// showProgress shows the running downloads on the taskbar, as one share of
// all their bytes, and only as it changes by a whole percent.
func (m *Model) showProgress() {
	if m.d.Progress == nil {
		return
	}
	var have, all int64
	active, known := false, true
	for _, j := range m.jobs.Peek() {
		if !j.State.Busy() {
			continue
		}
		active = true
		if j.State == jobs.Looking || j.Total <= 0 {
			known = false
			continue
		}
		have, all = have+j.Done, all+j.Total
	}
	next := [2]int{0, -1}
	if active {
		next[0] = 1
		if known && all > 0 {
			next[1] = int(min(have*100/all, 100))
		}
	}
	if next == m.taskbar {
		return
	}
	m.taskbar = next
	m.d.Progress(active, float64(next[1])/100)
}

// setNotify saves whether the end of the queue is told.
func (m *Model) setNotify(on bool) {
	m.notify.Set(on)
	if m.d.Settings == nil {
		return
	}
	st, err := m.d.Settings.Update(func(s *settings.Settings) { s.Notify = &on })
	if err != nil {
		m.saveErr.Set(m.now("settings.savefailed"))
		m.notify.Set(st.Notifies()) // what is really saved
		return
	}
	m.saveErr.Set("")
}

// ShowQueue opens the queue: a notification was pressed.
func (a *App) ShowQueue() { a.m.goTo(scrQueue) }
