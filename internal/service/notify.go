package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/diogoap/evcc-planner/internal/audit"
	"github.com/diogoap/evcc-planner/internal/config"
	"github.com/diogoap/evcc-planner/internal/homeassistant"
	"github.com/diogoap/evcc-planner/internal/model"
	"github.com/diogoap/evcc-planner/internal/rejected"
	"github.com/diogoap/evcc-planner/internal/store"
)

// ---- settings ----

// NotificationSettings returns the phone notification settings.
func (s *Service) NotificationSettings() (model.NotificationSettings, error) {
	return s.Store.NotificationSettings(model.DefaultNotificationSettings())
}

var notificationLabels = map[string]string{
	"enabled": "notifications", "phones": "phones", "linkUrl": "link address", "locationEntity": "car location sensor",
	"early": "early reminders", "earlyLeadMin": "early reminder time", "urgentLeadMin": "urgent reminder time",
	"quietFrom": "quiet hours", "quietTo": "quiet hours", "urgentInQuiet": "urgent reminders in quiet hours",
	"snoozeMin": "snooze", "problems": "charging problems", "questions": "questions", "ready": "ready messages",
	"solar": "solar reminders", "extra": "charge extra reminders", "arrival": "back home reminders",
	"arrivalInQuiet": "back home reminders in quiet hours", "prices": "plan changes after new prices",
	"evening": "evening reminder", "eveningAt": "evening reminder time", "planSent": "plans sent",
	"extraPlan": "extra plans created", "heatingOn": "car heating on", "coolingOn": "car cooling on",
}

// SaveNotificationSettings validates and stores the notification settings.
func (s *Service) SaveNotificationSettings(ctx context.Context, v model.NotificationSettings) (model.NotificationSettings, error) {
	v.LinkURL = strings.TrimSpace(v.LinkURL)
	v.LocationEntity = strings.TrimSpace(v.LocationEntity)
	if v.Phones == nil {
		v.Phones = []string{}
	}
	if err := v.Validate(); err != nil {
		return v, ValidationError{Msg: err.Error()}
	}
	ev := model.AuditEvent{Action: "settings.update", SubjectType: "settings", SubjectID: "notifications"}
	err := s.change(ctx, ev, func(tx *store.Store, e *model.AuditEvent) error {
		before, err := tx.NotificationSettings(model.DefaultNotificationSettings())
		if err != nil {
			return err
		}
		if err := tx.SaveNotificationSettings(v); err != nil {
			return err
		}
		e.Before, e.After = changes(before, v)
		e.Summary = "Saved notification settings (no changes)"
		if fields := fieldList(e.After, notificationLabels); fields != "" {
			e.Summary = "Changed notification settings: " + fields
		}
		return nil
	})
	// The Overview shows the car's location from the new sensor right away.
	if cs := s.state(); err == nil && cs.HA != nil {
		s.pollLocation(ctx, cs)
	}
	return v, err
}

// Phones lists the phones Home Assistant can notify.
func (s *Service) Phones(ctx context.Context) ([]string, error) {
	n := s.Clients().Notify
	if n == nil {
		return nil, invalid("%s", s.Clients().NotifyNote)
	}
	return n.Phones(ctx)
}

// ---- sending ----

// actionPrefix starts the ID of every button the planner puts on a
// notification, so presses for other apps are ignored.
const actionPrefix = "EVCCP_"

func actionID(verb string, id int64) string {
	return actionPrefix + strings.ToUpper(verb) + "_" + strconv.FormatInt(id, 10)
}

// parseAction splits a button ID into its verb and notification ID.
func parseAction(action string) (string, int64, bool) {
	rest, ok := strings.CutPrefix(action, actionPrefix)
	if !ok {
		return "", 0, false
	}
	verb, idText, ok := strings.Cut(rest, "_")
	id, err := strconv.ParseInt(idText, 10, 64)
	if !ok || err != nil {
		return "", 0, false
	}
	return strings.ToLower(verb), id, true
}

func notifyTag(n model.Notification) string { return "evcc-planner-" + strconv.FormatInt(n.ID, 10) }

// notifyAutoExtra tells the phones about an extra plan created
// automatically from charge extra (Settings → Notifications: Extra plans
// created), outside quiet hours. It is information only, sent with the
// other plan messages (queuePlanMessage).
func (s *Service) notifyAutoExtra(ctx context.Context, a *model.Adjustment, day *DayAdviceView) error {
	settings, err := s.NotificationSettings()
	if err != nil || !settings.Enabled || !settings.ExtraPlan || len(settings.Phones) == 0 || s.Clients().Notify == nil || a.Plan == nil {
		return err
	}
	if (&reminders{s: s, settings: settings}).quiet(s.now()) {
		return nil
	}
	soc := int(math.Round(a.Plan.SoC))
	return s.queuePlanMessage(&model.Notification{
		Key: fmt.Sprintf("extra_plan:%d", a.ID), Kind: model.NotifyExtraPlan, Title: "Extra plan created", PlanSoC: soc,
		Message: fmt.Sprintf("%s The plan asks EVCC for %d%% by %s and ends then.", day.Summary, soc, s.clockText(a.Plan.Time)),
		Verbs:   []string{model.VerbView},
	})
}

// queuePlanMessage keeps a message about a plan the planner made by itself
// until the end of the check (reminders.planMessages): of those made at the
// same time, such as a trip's plan after plugging in and the extra plan
// the AI plan then brings, only the one with the highest target is sent.
func (s *Service) queuePlanMessage(n *model.Notification) error {
	p, err := s.Settings()
	n.Title = phoneTitle(n.Kind, n.Title, err == nil && p.TripPlans == model.TripPlansAI)
	n.State, n.CreatedAt = model.NotifyPending, s.now()
	_, err = s.Store.SaveNotification(*n)
	return err
}

// notifyPlanSent tells the phones that the planner sent EVCC a plan for a
// departure by itself (Settings → Notifications: Plans sent), once per
// departure: later changes to that departure's plan stay quiet. Outside
// quiet hours; one sent in them is not told later, unless the departure's
// plan changes after them. It is information only, sent with the other
// plan messages (queuePlanMessage), and a failure doesn't fail the plan.
func (s *Service) notifyPlanSent(ctx context.Context, in SendPlanInput, at time.Time) {
	settings, err := s.NotificationSettings()
	if err != nil || !settings.Enabled || !settings.PlanSent || len(settings.Phones) == 0 || s.Clients().Notify == nil ||
		in.TripKey == "" || in.about == "" {
		return
	}
	if (&reminders{s: s, settings: settings}).quiet(s.now()) {
		return
	}
	key := "plan_sent:" + in.TripKey
	if old, err := s.Store.NotificationByKey(key); err != nil || old != nil {
		return
	}
	if err := s.queuePlanMessage(&model.Notification{
		Key: key, Kind: model.NotifyPlanSent, Title: "Plan sent", Subject: in.TripKey, PlanSoC: in.SoC,
		Message: fmt.Sprintf("EVCC charges to %d%% by %s for %s.", in.SoC, s.clockText(at), in.about),
		Verbs:   []string{model.VerbView},
	}); err != nil {
		s.Log.Warn("plan sent notification", "err", err)
	}
}

func verbTitle(verb string, settings model.NotificationSettings) string {
	switch verb {
	case model.VerbSnooze:
		return fmt.Sprintf("Remind in %d min", settings.SnoozeMin)
	case model.VerbSkip:
		return "Skip trip"
	case model.VerbView:
		return "View plan"
	case model.VerbCount:
		return "Count it"
	case model.VerbNoTrip:
		return "Not a trip"
	case model.VerbHeat:
		return "Heat now"
	case model.VerbCool:
		return "Cool now"
	}
	return verb
}

// AppTag starts every notification's title, so the phone shows where it
// comes from.
const AppTag = "[EVCC Planner]"

// AILabel ends the title of notifications about charging in AI mode.
const AILabel = "(🤖 AI mode)"

// notifyEmoji marks each kind of notification in its title.
var notifyEmoji = map[string]string{
	model.NotifyTest: "🔔", model.NotifyEarly: "🔌", model.NotifyUrgent: "⏰", model.NotifyLate: "🚨",
	model.NotifyStopped: "⚠️", model.NotifyUnplugged: "⚠️", model.NotifyMode: "⚠️", model.NotifyMissed: "❌",
	model.NotifyQuestion: "❓", model.NotifyReady: "✅", model.NotifySolar: "☀️", model.NotifyExtra: "🔋",
	model.NotifyExtraPlan: "🔌", model.NotifyArrived: "🏠", model.NotifyPrices: "💶", model.NotifyInfo: "⏭️",
	model.NotifyEvening: "🌙", model.NotifyPlanSent: "📤", model.NotifyHeatAsk: "❄️", model.NotifyHeatOn: "🔥",
	model.NotifyCoolAsk: "🌡️", model.NotifyCoolOn: "🧊",
	model.NotifyNoRoute: "🗺️",
}

// unlabelled kinds are not about how the car charges, so they don't say
// which trip plan mode is on.
var unlabelled = map[string]bool{
	model.NotifyTest: true, model.NotifyQuestion: true, model.NotifyHeatAsk: true, model.NotifyHeatOn: true,
	model.NotifyCoolAsk: true, model.NotifyCoolOn: true,
	model.NotifyNoRoute: true,
}

// titlePrefix is what comes before a kind's title on the phone.
func titlePrefix(kind string) string { return AppTag + " " + notifyEmoji[kind] }

// phoneTitle is a notification's title as the phones show it: "[EVCC
// Planner] 🔌 Extra plan created", ending in "(🤖 AI mode)" in AI mode
// when it is about charging.
func phoneTitle(kind, title string, ai bool) string {
	t := titlePrefix(kind) + " " + title
	if ai && !unlabelled[kind] {
		t += " " + AILabel
	}
	return t
}

// retryAfter are the waits before each new try of a failed send; after the
// last, it is given up (AUTOMATION.md).
var retryAfter = []time.Duration{2 * time.Minute, 5 * time.Minute, 15 * time.Minute}

// infoKinds are information only: done once they reach the phones.
var infoKinds = map[string]bool{
	model.NotifyTest: true, model.NotifyUnplugged: true, model.NotifyMissed: true, model.NotifyReady: true,
	model.NotifyExtraPlan: true, model.NotifyInfo: true, model.NotifyPlanSent: true,
}

// notifyEvent is the activity log entry about sending a notification.
func notifyEvent(n model.Notification, summary string) model.AuditEvent {
	ev := model.AuditEvent{
		Action: "notification.send", SubjectType: "notification", SubjectID: strconv.FormatInt(n.ID, 10),
		Summary: summary, Detail: audit.Marshal(map[string]any{"kind": n.Kind, "message": n.Message}),
	}
	if n.Subject != "" {
		ev.Related = "trip:" + n.Subject
	}
	return ev
}

// deliver sends a notification to the chosen phones and stores it with
// the outcome, recorded in the activity log. A new notification (ID 0) is
// stored first, so its buttons can name it, with its title as the phones
// show it (phoneTitle). When no phone gets it, it is tried
// again later (not a test): the activity log has the first failure and the
// outcome, not every try.
func (s *Service) deliver(ctx context.Context, n *model.Notification, settings model.NotificationSettings) error {
	notifier := s.Clients().Notify
	if notifier == nil {
		return invalid("%s", s.Clients().NotifyNote)
	}
	now := s.now()
	if n.ID == 0 && !strings.HasPrefix(n.Title, AppTag) {
		p, err := s.Settings()
		n.Title = phoneTitle(n.Kind, n.Title, err == nil && p.TripPlans == model.TripPlansAI)
	}
	if n.ID == 0 {
		n.CreatedAt, n.State = now, model.NotifySent
		saved, err := s.Store.SaveNotification(*n)
		if err != nil {
			return err
		}
		*n = saved
	}
	msg := homeassistant.Message{Title: n.Title, Text: n.Message, Tag: notifyTag(*n), Urgent: n.Urgent, Link: settings.LinkURL}
	for _, v := range n.Verbs {
		switch {
		case v != model.VerbView:
			msg.Actions = append(msg.Actions, homeassistant.Action{ID: actionID(v, n.ID), Title: verbTitle(v, settings)})
		case settings.LinkURL != "":
			msg.Actions = append(msg.Actions, homeassistant.Action{Title: verbTitle(v, settings), URI: settings.LinkURL})
		}
	}
	var errs []error
	for _, p := range settings.Phones {
		if err := notifier.Notify(ctx, p, msg); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
		}
	}
	ev := notifyEvent(*n, fmt.Sprintf("Sent %q to %s", n.Title, plural(len(settings.Phones)-len(errs), "phone")))
	err := errors.Join(errs...)
	if err != nil && len(errs) == len(settings.Phones) {
		s.mu.Lock()
		s.sendErr, s.sendErrAt = err, now
		s.mu.Unlock()
		return errors.Join(err, s.sendFailed(ctx, n, err, ev))
	}
	s.mu.Lock()
	s.sendErr = nil
	s.mu.Unlock()
	if n.Tries > 0 {
		ev.Summary += fmt.Sprintf(" on try %d", n.Tries+1)
		n.Note = fmt.Sprintf("Sent on try %d", n.Tries+1)
	}
	n.State, n.SentAt, n.SnoozedUntil, n.Tries, n.RetryAt = model.NotifySent, &now, nil, 0, nil
	if err != nil {
		ev.Error = err.Error()
	}
	s.Log.Info("notification sent", "kind", n.Kind, "title", n.Title)
	return s.change(ctx, ev, func(tx *store.Store, e *model.AuditEvent) error {
		_, err := tx.SaveNotification(*n)
		return err
	})
}

// sendFailed stores a send that reached no phone: tried again after the
// next wait, or failed for good after the last (tests at once).
func (s *Service) sendFailed(ctx context.Context, n *model.Notification, err error, ev model.AuditEvent) error {
	n.Tries++
	ev.Outcome, ev.Error = model.OutcomeFailure, err.Error()
	switch {
	case n.Kind == model.NotifyTest:
		n.State, n.Note = model.NotifyFailed, err.Error()
		ev.Summary = fmt.Sprintf("Sending %q failed", n.Title)
	case n.Tries <= len(retryAfter):
		at := s.now().Add(retryAfter[n.Tries-1])
		n.State, n.RetryAt = model.NotifyRetrying, &at
		n.Note = fmt.Sprintf("Not sent (%v); trying again at %s", err, s.clockText(at))
		ev.Summary = fmt.Sprintf("Sending %q failed; trying again at %s", n.Title, s.clockText(at))
	default:
		n.State, n.RetryAt = model.NotifyFailed, nil
		n.Note = fmt.Sprintf("Not sent after %d tries (%v)", n.Tries, err)
		ev.Summary = fmt.Sprintf("Sending %q failed %d times; given up", n.Title, n.Tries)
	}
	if n.Tries == 1 || n.State == model.NotifyFailed {
		s.record(ctx, ev)
	}
	_, serr := s.Store.SaveNotification(*n)
	return serr
}

// stopRetrying ends a notification whose send is tried again, without
// sending it, and records why: a failure unless it is no longer needed.
func (s *Service) stopRetrying(ctx context.Context, n *model.Notification, state, why string) error {
	n.State, n.Note, n.RetryAt = state, "Not sent: "+why, nil
	ev := notifyEvent(*n, fmt.Sprintf("Stopped sending %q: %s", n.Title, why))
	if state == model.NotifyFailed {
		ev.Outcome = model.OutcomeFailure
	}
	s.record(ctx, ev)
	_, err := s.Store.SaveNotification(*n)
	return err
}

// resolve marks a notification done and clears it from the phones.
func (s *Service) resolve(ctx context.Context, n *model.Notification, note string, settings model.NotificationSettings) error {
	now := s.now()
	if n.State == model.NotifyRetrying {
		n.ResolvedAt = &now
		return s.stopRetrying(ctx, n, model.NotifyDone, strings.ToLower(note[:1])+note[1:])
	}
	wasOnPhone := n.State == model.NotifySent
	n.State, n.Note, n.ResolvedAt, n.SnoozedUntil = model.NotifyDone, note, &now, nil
	if _, err := s.Store.SaveNotification(*n); err != nil {
		return err
	}
	if notifier := s.Clients().Notify; notifier != nil && wasOnPhone {
		for _, p := range settings.Phones {
			if err := notifier.Clear(ctx, p, notifyTag(*n)); err != nil {
				s.Log.Warn("clearing a notification failed", "phone", p, "err", err)
			}
		}
	}
	return nil
}

// SendTestNotification sends a notification right away to check the setup.
func (s *Service) SendTestNotification(ctx context.Context) (*model.Notification, error) {
	settings, err := s.NotificationSettings()
	if err != nil {
		return nil, err
	}
	if len(settings.Phones) == 0 {
		return nil, invalid("choose a phone first")
	}
	n := &model.Notification{
		// Unique even with a fixed clock (tests, demo).
		Key: "test:" + strconv.FormatInt(time.Now().UnixNano(), 36), Kind: model.NotifyTest, Title: "Test notification",
		Message: "This phone gets plug-in reminders.", Verbs: []string{model.VerbView},
	}
	if err := s.deliver(ctx, n, settings); err != nil {
		return n, err
	}
	n.State, n.Note = model.NotifyDone, "Test"
	_, err = s.Store.SaveNotification(*n)
	return n, err
}

// RecentNotifications lists the newest notifications.
func (s *Service) RecentNotifications() ([]model.Notification, error) {
	return s.Store.RecentNotifications(20)
}

// ---- buttons ----

// HandleAction acts on a button pressed on a phone notification. Buttons
// of other apps are ignored; a button of a notification that is no longer
// open changes nothing.
func (s *Service) HandleAction(ctx context.Context, action string) error {
	verb, id, ok := parseAction(action)
	if !ok {
		return nil
	}
	ctx = audit.WithSource(ctx, model.SourceNotification)
	n, err := s.Store.Notification(id)
	if IsNotFound(err) {
		return invalid("unknown notification %d", id)
	}
	if err != nil {
		return err
	}
	settings, err := s.NotificationSettings()
	if err != nil {
		return err
	}
	if !n.Open() {
		s.Log.Info("button of a closed notification", "id", id, "verb", verb)
		return nil
	}
	title := verbTitle(verb, settings)
	ev := model.AuditEvent{Action: "notification.action", SubjectType: "notification", SubjectID: strconv.FormatInt(n.ID, 10)}
	if n.Subject != "" {
		ev.Related = "trip:" + n.Subject
	}
	off, on := false, true
	switch verb {
	case model.VerbSnooze:
		until := s.now().Add(time.Duration(settings.SnoozeMin) * time.Minute)
		if n.Latest != nil && until.After(*n.Latest) {
			until = *n.Latest
		}
		n.State, n.SnoozedUntil = model.NotifySnoozed, &until
		n.Note = "Snoozed until " + until.In(s.loc()).Format("15:04")
		ev.Summary = fmt.Sprintf("%s pressed: %q snoozed until %s", title, n.Title, until.In(s.loc()).Format("15:04"))
		return s.change(ctx, ev, func(tx *store.Store, e *model.AuditEvent) error {
			_, err := tx.SaveNotification(n)
			return err
		})
	case model.VerbSkip, model.VerbNoTrip, model.VerbCount:
		in := TripInput{Enabled: &off}
		note := "Trip turned off"
		if verb == model.VerbCount {
			in, note = TripInput{Reviewed: &on}, "Counted as a car trip"
		}
		if n.Subject == "" {
			return invalid("this notification is not about a trip")
		}
		if err := s.UpdateTrip(ctx, n.Subject, in); err != nil {
			return err
		}
		ev.Summary = fmt.Sprintf("%s pressed on %q: %s", title, n.Title, strings.ToLower(note[:1])+note[1:])
		s.record(ctx, ev)
		if err := s.resolve(ctx, &n, note, settings); err != nil {
			return err
		}
		if verb == model.VerbSkip {
			return s.confirmSkip(ctx, n, settings)
		}
		return nil
	case model.VerbHeat, model.VerbCool:
		return s.climateNow(ctx, n, settings, title)
	}
	return invalid("unknown button %q", verb)
}

// confirmSkip tells the phone what the planner aims for after a skipped
// trip.
func (s *Service) confirmSkip(ctx context.Context, skipped model.Notification, settings model.NotificationSettings) error {
	view, err := s.Plan(ctx)
	if err != nil {
		return err
	}
	text := "No trip needs charging now."
	if t := view.Control.Target; t != nil {
		text = fmt.Sprintf("The next target is %d%% by %s for %s.", t.SoC, s.clockText(t.ReadyBy), t.Title)
	}
	n := &model.Notification{
		Key: fmt.Sprintf("info:skip:%d", skipped.ID), Kind: model.NotifyInfo, Subject: skipped.Subject,
		Title: "Trip skipped", Message: text, Verbs: []string{model.VerbView},
	}
	if err := s.deliver(ctx, n, settings); err != nil {
		return err
	}
	n.State, n.Note = model.NotifyDone, "Information"
	_, err = s.Store.SaveNotification(*n)
	return err
}

// clockText is a time today ("10:20") or on another day ("Thu 17:00").
func (s *Service) clockText(t time.Time) string {
	l := t.In(s.loc())
	if l.Format("2006-01-02") == s.now().In(s.loc()).Format("2006-01-02") {
		return l.Format("15:04")
	}
	return l.Format("Mon 15:04")
}

// ---- listener ----

// listenRecheck is how often the button listener checks that its settings
// still apply, and waits while notifications are off.
var listenRecheck = 5 * time.Second

// ListenNotificationActions keeps a connection to Home Assistant for
// button presses while notifications are on, reconnecting after failures,
// until ctx ends.
func (s *Service) ListenNotificationActions(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		cs := s.state()
		settings, err := s.NotificationSettings()
		if err != nil || !settings.Enabled || cs.Actions == nil {
			s.setListener(nil, false)
			sleep(ctx, listenRecheck)
			continue
		}
		lctx, cancel := context.WithCancel(ctx)
		go func() {
			t := time.NewTicker(listenRecheck)
			defer t.Stop()
			for {
				select {
				case <-lctx.Done():
					return
				case <-t.C:
					n, err := s.NotificationSettings()
					if s.state().gen != cs.gen || (err == nil && !n.Enabled) {
						cancel()
						return
					}
				}
			}
		}()
		err = cs.Actions.ListenActions(lctx, func() {
			backoff = time.Second
			s.setListener(nil, true)
		}, func(id string) {
			if err := s.HandleAction(ctx, id); err != nil {
				s.Log.Warn("notification button failed", "action", id, "err", err)
			}
		})
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			// Each new problem is logged once, not on every retry.
			if prev := s.setListener(err, false); prev == nil || prev.Error() != err.Error() {
				s.Log.Warn("notification button listener", "err", err)
			}
			sleep(ctx, backoff)
			backoff = min(2*backoff, time.Minute)
			continue
		}
		s.setListener(nil, false)
	}
}

// setListener stores the button listener's state and returns its previous
// error.
func (s *Service) setListener(err error, connected bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.listenErr
	s.listenErr, s.listenOK = err, connected
	return prev
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// notificationConnection reports the phone notification status.
func (s *Service) notificationConnection() ConnectionView {
	c := ConnectionView{Name: "Phone notifications", Mode: s.Cfg.HomeAssistant.Mode}
	settings, err := s.NotificationSettings()
	s.mu.RLock()
	lerr, ok := s.listenErr, s.listenOK
	serr, serrAt := s.sendErr, s.sendErrAt
	s.mu.RUnlock()
	switch {
	case err != nil:
		c.Status, c.Detail = "error", err.Error()
	case s.Clients().Notify == nil:
		c.Status, c.Detail = "not_configured", s.Clients().NotifyNote
	case !settings.Enabled:
		c.Status, c.Detail = "not_configured", "Off; turn them on under Settings → Notifications"
	case serr != nil:
		c.Status, c.Detail = "error", fmt.Sprintf("%s; the last message failed at %s: %v",
			plural(len(settings.Phones), "phone"), s.clockText(serrAt), serr)
		c.Fix = "Failed messages are tried again for about 20 minutes. Check Home Assistant and the phone's Companion app."
		if rejected.Is(serr) {
			renewKey(&c, s.Cfg.HomeAssistant.TokenEnv)
		}
	case errors.Is(lerr, homeassistant.ErrNotAdmin):
		c.Status, c.Detail = "error", plural(len(settings.Phones), "phone")+"; sending works, but "+lerr.Error()+
			". Make the token's user an administrator in Home Assistant."
	case lerr != nil:
		c.Status, c.Detail = "error", plural(len(settings.Phones), "phone")+"; button presses: "+lerr.Error()
		c.Fix = "Button presses reach the planner again once it reconnects; it keeps trying."
		if rejected.Is(lerr) {
			renewKey(&c, s.Cfg.HomeAssistant.TokenEnv)
		}
	case s.Cfg.HomeAssistant.Mode == config.ModeStub:
		c.Status, c.Detail = "stub", "Demo phone; press its buttons under Settings → Notifications"
	case ok:
		c.Status, c.Detail = "ok", plural(len(settings.Phones), "phone")+"; button presses connected"
	default:
		c.Status, c.Detail = "ok", plural(len(settings.Phones), "phone")+"; connecting for button presses"
	}
	if err == nil && settings.Enabled && len(settings.Phones) > 0 && s.Clients().Notify != nil {
		c.Actions = []string{ActionTest}
	}
	return c
}
