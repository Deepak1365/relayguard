// relay delivers outbox messages (side effects the worker recorded in the
// same transaction as an event's effect) to SINK_URL, at least once, with a
// stable Idempotency-Key so the consumer can make the EFFECT happen once.
//
// Per message:
//
//  1. CLAIM (its own statement, committed immediately): attempts+1 and a lease
//     via next_attempt_at, like the worker's claim. A relay that crashes
//     mid-send still used up the attempt, so a message that kills the relay
//     every time is dead-lettered instead of looping forever.
//  2. SEND (no transaction, no row lock): POST the stored payload. Holding a
//     transaction across the HTTP call was rejected: it pins a connection
//     during network I/O, and it does not help anyway, because a crash after
//     the send and before COMMIT rolls back the "sent" mark while the
//     consumer already has the message.
//  3. RECORD the outcome in one statement (see markSent and recordFailure for
//     which statements are fenced and why).
//
// Delivery is at-least-once by design: a crash or lost ack between SEND and
// RECORD resends the same bytes with the same key, and the consumer absorbs
// the duplicate. "Exactly once" holds for EFFECTS at a consumer that honours
// the key, never for raw deliveries.
//
// Settings (environment, .env via internal/config):
//
//	DATABASE_URL        required
//	SINK_URL            required, http(s) URL of the consumer; no default, so
//	                    a misconfigured relay cannot send to a guessed address
//	RELAY_LEASE         claim lease, default 10s (same as the worker)
//	RELAY_SEND_TIMEOUT  timeout of one HTTP exchange, default 5s; must be
//	                    below RELAY_LEASE (startup refuses otherwise)
//	FAULT_CRASH_RATE, FAULT_SEED  crash injection at before_send / after_send
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Deepak1365/relayguard/internal/config"
	"github.com/Deepak1365/relayguard/internal/db"
	"github.com/Deepak1365/relayguard/internal/fault"
	"github.com/Deepak1365/relayguard/internal/outbox"
)

const (
	maxAttempts        = 8
	maxBackoff         = time.Minute
	pollInterval       = 500 * time.Millisecond
	defaultLease       = 10 * time.Second
	defaultSendTimeout = 5 * time.Second
	// errBodyLimit bounds how much of an error response goes into last_error.
	errBodyLimit = 512
)

// settings is the relay's validated configuration.
type settings struct {
	databaseURL string
	sinkURL     string
	lease       time.Duration
	sendTimeout time.Duration
}

// loadSettings reads and validates the configuration through getenv (os.Getenv
// in main), so the checks are unit tested on the same code path.
func loadSettings(getenv func(string) string) (settings, error) {
	s := settings{
		databaseURL: getenv("DATABASE_URL"),
		sinkURL:     getenv("SINK_URL"),
		lease:       defaultLease,
		sendTimeout: defaultSendTimeout,
	}
	if s.databaseURL == "" {
		return settings{}, errors.New("DATABASE_URL is not set")
	}
	if s.sinkURL == "" {
		return settings{}, errors.New("SINK_URL is not set")
	}
	u, err := url.Parse(s.sinkURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return settings{}, errors.New("SINK_URL must be an absolute http(s) URL")
	}
	for _, d := range []struct {
		name string
		dst  *time.Duration
	}{{"RELAY_LEASE", &s.lease}, {"RELAY_SEND_TIMEOUT", &s.sendTimeout}} {
		if v := getenv(d.name); v != "" {
			parsed, err := time.ParseDuration(v)
			if err != nil || parsed <= 0 {
				return settings{}, fmt.Errorf("invalid %s %q (use e.g. 10s)", d.name, v)
			}
			*d.dst = parsed
		}
	}
	// If a send could outlast the lease, another relay could re-claim the row
	// while this one is still waiting for the answer, so two sends of the
	// same message would routinely overlap. The key makes that harmless at
	// the consumer, but the lease exists to prevent it, so refuse the setting
	// instead of quietly weakening it. (Lease > timeout does not make overlap
	// impossible: the DB update after the send, or a stalled process, can
	// still outlive the lease. The fences below cover those cases.)
	if s.lease <= s.sendTimeout {
		return settings{}, fmt.Errorf("RELAY_LEASE (%s) must be greater than RELAY_SEND_TIMEOUT (%s)", s.lease, s.sendTimeout)
	}
	return s, nil
}

type relay struct {
	pool        *pgxpool.Pool
	client      *http.Client
	sinkURL     string
	lease       time.Duration
	sendTimeout time.Duration
	faults      *fault.Injector
}

func main() {
	if err := config.LoadDotEnv(".env"); err != nil {
		log.Fatalf("loading .env: %v", err)
	}
	cfg, err := loadSettings(os.Getenv)
	if err != nil {
		log.Fatalf("relay config: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	pool, err := db.Connect(ctx, cfg.databaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()

	// Fault points: "before_send" (claimed, nothing sent) and "after_send"
	// (the consumer answered, the outcome is not recorded yet: the case that
	// forces a resend with the same key).
	faults := fault.FromEnv()
	if faults.Enabled() {
		log.Printf("FAULT INJECTION ON: %s", faults)
	}
	r := newRelay(pool, faults, cfg)

	// Only the host is logged: a real SINK_URL could carry credentials in its
	// path or query.
	host := cfg.sinkURL
	if u, err := url.Parse(cfg.sinkURL); err == nil {
		host = u.Host
	}
	log.Printf("RelayGuard relay started (sink host %s, lease %s, send timeout %s, max attempts %d)",
		host, cfg.lease, cfg.sendTimeout, maxAttempts)
	for {
		processed, err := r.processOne(ctx)
		if ctx.Err() != nil {
			log.Println("RelayGuard relay stopping")
			return
		}
		if err != nil {
			log.Printf("RelayGuard relay error: %v", err)
		}
		if !processed || err != nil {
			select {
			case <-ctx.Done():
				log.Println("RelayGuard relay stopping")
				return
			case <-time.After(pollInterval):
			}
		}
	}
}

// newRelay is shared by main and the crash test's child process, so that test
// exercises the real wiring.
func newRelay(pool *pgxpool.Pool, faults *fault.Injector, cfg settings) *relay {
	return &relay{
		pool:    pool,
		sinkURL: cfg.sinkURL,
		client: &http.Client{
			// A redirect would make net/http re-send a POST as a GET without
			// the body (301/302/303). Return the 3xx instead; it is treated
			// as a permanent failure (see classify).
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		lease:       cfg.lease,
		sendTimeout: cfg.sendTimeout,
		faults:      faults,
	}
}

// claimed is one claimed outbox row. (id, attempts) is the claim token.
// attempts only increases while the row is pending; it is lowered once, by the
// move to terminal dead (deadLetterCrashed records maxAttempts), and every
// fenced update also requires status = 'pending', so a reused token never
// matches. If an admin "resend" that resets attempts on a live row is ever
// added, it must also add a monotonic generation to this token (the Phase 6
// step 5a lesson).
type claimed struct {
	id       int64
	attempts int
	msg      outbox.Message
}

// processOne claims and handles at most one ready message. It reports whether
// a message was claimed.
func (r *relay) processOne(ctx context.Context) (bool, error) {
	c, ok, err := r.claim(ctx)
	if err != nil || !ok {
		return false, err
	}
	if c.attempts > maxAttempts {
		// Attempts 1..maxAttempts all ended without a recorded outcome: the
		// relay crashed (or was killed) during each one. Stop retrying.
		_, err := r.deadLetterCrashed(ctx, c)
		return true, err
	}
	return true, r.deliver(ctx, c)
}

// claim records an attempt and leases the next ready message in one
// statement that commits immediately. SKIP LOCKED skips a row another relay is
// claiming right now; after this statement no lock is held at all, the lease
// alone keeps other relays away. Order follows the partial index
// outbox_pending_idx (next_attempt_at, id).
func (r *relay) claim(ctx context.Context) (claimed, bool, error) {
	var c claimed
	err := r.pool.QueryRow(ctx, `
		WITH next AS (
			SELECT id FROM outbox
			WHERE status = 'pending' AND next_attempt_at <= now()
			ORDER BY next_attempt_at, id
			LIMIT 1
			FOR NO KEY UPDATE SKIP LOCKED
		)
		UPDATE outbox AS o
		SET attempts = o.attempts + 1,
		    next_attempt_at = now() + make_interval(secs => $1)
		FROM next
		WHERE o.id = next.id
		RETURNING o.id, o.attempts, o.inbox_id, o.generation, o.kind, o.idempotency_key, o.payload::text`,
		r.lease.Seconds()).Scan(&c.id, &c.attempts, &c.msg.InboxID, &c.msg.Generation,
		&c.msg.Kind, &c.msg.IdempotencyKey, &c.msg.Payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return claimed{}, false, nil
	}
	if err != nil {
		return claimed{}, false, fmt.Errorf("claim outbox: %w", err)
	}
	return c, true, nil
}

// deadLetterCrashed marks a message dead after its claim found attempts above
// maxAttempts. Fenced by the token like recordFailure: if this relay stalled
// past its lease and another relay re-claimed the row, the row is no longer
// ours. It records maxAttempts (the attempts that really ran), like the
// worker's deadLetterCrashed.
//
// The message may well have been DELIVERED: a relay that crashes at
// after_send every time sends the message eight times and never records it.
// So "dead" means "the relay gave up", not "the consumer never got it"; the
// consumer's side is the only truth about delivery.
func (r *relay) deadLetterCrashed(ctx context.Context, c claimed) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE outbox
		SET status = 'dead', attempts = $3,
		    last_error = format('gave up after %s attempts without a recorded outcome (relay crashed each time?); last error: %s',
		                        $3::int, COALESCE(last_error, 'none'))
		WHERE id = $1 AND status = 'pending' AND attempts = $2`,
		c.id, c.attempts, maxAttempts)
	if err != nil {
		return false, fmt.Errorf("dead-letter outbox %d: %w", c.id, err)
	}
	if tag.RowsAffected() == 0 {
		log.Printf("RelayGuard relay lost claim on outbox row %d before dead-lettering", c.id)
		return false, nil
	}
	log.Printf("RelayGuard relay DEAD outbox row %d (%s) after %d attempts without an outcome", c.id, c.msg.Kind, maxAttempts)
	return true, nil
}

// sendResult is what one HTTP exchange produced.
type sendResult struct {
	status int   // 0 if no response arrived
	err    error // transport error or timeout; nil when status != 0
	detail string
}

// deliver sends one claimed message and records the outcome.
func (r *relay) deliver(ctx context.Context, c claimed) error {
	r.faults.Maybe("before_send")
	res := r.send(ctx, c.msg)
	// The crash that matters: the consumer has (or may have) the message, the
	// row still says pending. The next claim resends the same bytes with the
	// same key.
	r.faults.Maybe("after_send")

	switch classify(res) {
	case outcomeSent:
		return r.markSent(ctx, c)
	case outcomeRetry:
		if c.attempts >= maxAttempts {
			return r.recordFailure(ctx, c, "dead", res.detail, 0)
		}
		return r.recordFailure(ctx, c, "pending", res.detail, backoff(c.attempts))
	default:
		return r.recordFailure(ctx, c, "dead", "permanent: "+res.detail, 0)
	}
}

// send performs one POST bounded by sendTimeout. No database state is held
// while it runs.
func (r *relay) send(ctx context.Context, m outbox.Message) sendResult {
	ctx, cancel := context.WithTimeout(ctx, r.sendTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.sinkURL, strings.NewReader(string(m.Payload)))
	if err != nil {
		return sendResult{err: err, detail: fmt.Sprintf("build request: %v", err)}
	}
	req.Header.Set("Content-Type", "application/json")
	// The stored key, never a fresh one: the key is what turns a resend into a
	// harmless replay at the consumer (TestDBRelayCrashAfterSendResendsSameKey).
	req.Header.Set(outbox.HeaderIdempotencyKey, m.IdempotencyKey)
	resp, err := r.client.Do(req)
	if err != nil {
		// *url.Error repeats the full URL (path and query) in its text, and a
		// real SINK_URL may carry credentials there; keep only the cause.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return sendResult{err: err, detail: fmt.Sprintf("send: %v", err)}
	}
	defer resp.Body.Close()
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, errBodyLimit))
	// Drain a little more so the connection can be reused; bounded so a huge
	// body cannot stall the relay past its timeout budget.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return sendResult{status: resp.StatusCode,
		detail: fmt.Sprintf("consumer answered %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))}
}

type outcome int

const (
	outcomeSent outcome = iota
	outcomeRetry
	outcomePermanent
)

// classify maps one exchange to what the relay does next. Retry: no answer
// (connection error, timeout), 5xx, 408 (request timeout), 409 (conflict, e.g.
// the consumer is still processing the same key) and 429 (rate limited). Every
// other non-2xx is permanent (the request itself is wrong; sending it again
// cannot help). 3xx is permanent too: a followed redirect would turn the POST
// into a body-less GET, so redirects are not followed (see newRelay) and the
// misconfigured SINK_URL surfaces as a dead row instead of a silent no-op.
func classify(res sendResult) outcome {
	switch {
	case res.status == 0:
		return outcomeRetry
	case res.status >= 200 && res.status < 300:
		return outcomeSent
	case res.status >= 500, res.status == http.StatusRequestTimeout,
		res.status == http.StatusConflict, res.status == http.StatusTooManyRequests:
		return outcomeRetry
	default:
		return outcomePermanent
	}
}

// markSent records a confirmed delivery. Deliberately NOT fenced by attempts:
// a 2xx is a fact about the consumer, no matter which claim it came from. If
// this relay's lease expired and another relay re-claimed the row, the other
// relay's send carries the same key, so the consumer treats it as a replay;
// refusing to record our confirmed delivery would only cause one more resend
// (or, after enough of them, a dead row for a message that was delivered).
// The status guard stays: never turn a dead row back into sent, and never
// overwrite an earlier sent_at.
//
// Known, documented: a row can end DEAD although the consumer has the effect
// (lost acks or crashes after the send on every attempt, or a stale relay's
// 2xx arriving after another claim dead-lettered the row). The checker must
// report such a row as outbox_dead, never as "not delivered".
func (r *relay) markSent(ctx context.Context, c claimed) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE outbox SET status = 'sent', sent_at = now()
		WHERE id = $1 AND status = 'pending'`, c.id)
	if err != nil {
		return fmt.Errorf("mark outbox %d sent: %w", c.id, err)
	}
	if tag.RowsAffected() == 0 {
		log.Printf("RelayGuard relay delivered outbox row %d (%s) but it is no longer pending (already sent, or dead but delivered)",
			c.id, c.msg.Kind)
		return nil
	}
	log.Printf("RelayGuard relay sent outbox row %d (%s), attempt %d", c.id, c.msg.Kind, c.attempts)
	return nil
}

// recordFailure records a failed attempt: status "pending" schedules a retry
// after delay, "dead" gives up. Fenced by the claim token (attempts = ours and
// still pending): if our lease expired and another relay re-claimed the row,
// that relay owns its fate now. Without the fence our stale failure would
// overwrite the newer claim's lease with our backoff (letting a third relay
// send while the second is still sending) or dead-letter a row the newer
// claim may be delivering successfully right now
// (TestDBRelayStaleFailureFenced).
func (r *relay) recordFailure(ctx context.Context, c claimed, status, detail string, delay time.Duration) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE outbox
		SET status = $3, last_error = $4,
		    next_attempt_at = CASE WHEN $3 = 'pending' THEN now() + make_interval(secs => $5) ELSE next_attempt_at END
		WHERE id = $1 AND attempts = $2 AND status = 'pending'`,
		c.id, c.attempts, status, detail, delay.Seconds())
	if err != nil {
		return fmt.Errorf("record outbox %d failure: %w", c.id, err)
	}
	if tag.RowsAffected() == 0 {
		log.Printf("RelayGuard relay lost claim on outbox row %d; not recording: %s", c.id, detail)
		return nil
	}
	if status == "dead" {
		log.Printf("RelayGuard relay DEAD outbox row %d (%s) at attempt %d/%d: %s", c.id, c.msg.Kind, c.attempts, maxAttempts, detail)
	} else {
		log.Printf("RelayGuard relay retry outbox row %d (%s) in %s, attempt %d/%d: %s",
			c.id, c.msg.Kind, delay, c.attempts, maxAttempts, detail)
	}
	return nil
}

// backoff doubles the wait after each failure: 1s, 2s, 4s ... capped at
// maxBackoff. Same schedule as the worker's.
func backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := time.Second << (attempt - 1)
	if d <= 0 || d > maxBackoff {
		return maxBackoff
	}
	return d
}
