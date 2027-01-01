package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// _afterID is the id the chat knows an event by, for the event a card or notice goes after: an
// owner message's id, or the id of the reply its timer run, job-end run or first run on a job left. A
// timer fire put back to wait has no run, and a run that left no reply (a quiet brief, a tidy) has no
// message, so their cards and notices follow no message (an empty id) and go at the end.
const _afterID = `CASE WHEN e.source IN ('timer', 'job', 'start')
	THEN COALESCE((SELECT 'r' || o.run_id FROM outbox o WHERE o.run_id = e.run_id), '')
	ELSE e.source_id END`

// _cardColumns are the columns every card read selects, in scan order; the third is the id of the
// message the chat shows the card after (see _afterID).
const _cardColumns = `c.id, c.bot_id, ` + _afterID + `, c.kind, c.key, c.channel, c.label, c.reply_to, c.text,
	COALESCE(c.final, ''), c.input, c.draft_id, c.draft_hash, c.state, COALESCE(c.result, ''),
	c.created_at, c.updated_at, u.card_id IS NOT NULL, u.undone_at IS NOT NULL`

// ErrNoCard is returned for a card id that is not the bot's.
var ErrNoCard = errors.New("no such card")

// Card is an action waiting for the owner's click, or what became of it.
type Card struct {
	ID        int64
	Bot       int64
	After     string
	Kind      string
	Key       string
	Channel   string
	Label     string // who or where the bot says the send goes to; "" on a card from before labels
	ReplyTo   string
	Text      string
	Final     string // what the click used; "" before one
	Input     json.RawMessage
	DraftID   string // the progress item the text came from, "" when none
	DraftHash string // its hash when the card was proposed
	State     string
	Result    string
	At        time.Time
	Updated   time.Time // when it last changed state; At while pending
	Applied   bool      // it applies without a click, and can be undone once done
	Undone    bool
	Replaces  bool // set only by AddCard: the new card ended an older pending one
}

// NewCard is a card a run proposes.
type NewCard struct {
	Kind    string
	Key     string // a retried run proposes the same key
	Channel string
	Label   string
	ReplyTo string
	Text    string
	Input   json.RawMessage // what the kind needs besides these; nil is {}
	// DraftID and DraftHash say which saved progress item the text came from, when one did.
	DraftID   string
	DraftHash string
	// Replaces ends the bot's older pending cards of this kind to the same channel and thread as
	// replaced.
	Replaces bool
	// Undo makes a card the caller applies at once, and the owner can undo.
	Undo bool
}

// Told words how a card ended, for the event the bot is told it by; c has its new state.
type Told func(c Card) string

// _notReasked leaves out a card the owner discarded when run ? holds a message they sent after that, as
// they may be asking for it. A send is never left out: cards.8. Event ids give the order, as both can
// come in one millisecond.
const _notReasked = ` AND NOT (c.kind != 'send' AND c.state = 'discarded' AND EXISTS (SELECT 1 FROM events m
	JOIN events d ON d.bot_id = c.bot_id AND d.source = 'card' AND d.source_id = 'c' || c.id AND m.id > d.id
	WHERE m.bot_id = c.bot_id AND m.run_id = ? AND m.source = 'chat'))`

// AddCard stores a pending card for the run unless the run already has it: a card of the same
// kind and key whose after_event the run took, which a retried run finds again. existing is that
// card, in its state now, and nothing is stored; one that is no send, and that the owner discarded and
// has written since, is not it. Otherwise the bot's older pending cards that n replaces end as
// replaced, each telling the bot by told, in the same transaction. The run must still hold its events.
func (s *Store) AddCard(ctx context.Context, runID int64, n NewCard,
	told Told) (c Card, existing bool, err error) {
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		var bot int64
		err := tx.QueryRowContext(ctx, "SELECT bot_id FROM runs WHERE id = ?", runID).Scan(&bot)
		if err != nil {
			return fmt.Errorf("find run: %w", err)
		}
		found, err := cards(ctx, tx, `WHERE c.bot_id = ? AND c.kind = ? AND c.key = ?
			AND c.after_event IN (SELECT id FROM events WHERE run_id = ?)`+_notReasked, bot, n.Kind, n.Key, runID, runID)
		if err != nil {
			return err
		}
		if len(found) > 0 {
			c, existing = found[0], true
			return nil
		}
		var old []Card
		if n.Replaces {
			old, err = cards(ctx, tx, `WHERE c.bot_id = ? AND c.kind = ? AND c.state = 'pending'
				AND ltrim(c.channel, '#') = ltrim(?, '#') AND c.reply_to = ?`,
				bot, n.Kind, n.Channel, n.ReplyTo)
			if err != nil {
				return err
			}
			for _, o := range old {
				if _, err := move(ctx, tx, o, "replaced", "", "", told); err != nil {
					return err
				}
			}
		}
		input := n.Input
		if input == nil {
			input = json.RawMessage("{}")
		}
		now := nowMs()
		res, err := tx.ExecContext(ctx, `INSERT INTO cards (bot_id, run_id, after_event, kind, key,
			channel, label, reply_to, text, input, draft_id, draft_hash, state, created_at, updated_at)
			VALUES (?, ?, (SELECT max(id) FROM events WHERE run_id = ? AND source IN ('chat', 'timer', 'job', 'start')),
			?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)`,
			bot, runID, runID, n.Kind, n.Key, n.Channel, n.Label, n.ReplyTo, n.Text, string(input),
			n.DraftID, n.DraftHash, now, now)
		if err != nil {
			return fmt.Errorf("add card: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("add card: %w", err)
		}
		if n.Undo {
			if _, err := tx.ExecContext(ctx, "INSERT INTO undos (card_id) VALUES (?)", id); err != nil {
				return fmt.Errorf("add undo: %w", err)
			}
		}
		made, err := cards(ctx, tx, "WHERE c.id = ?", id)
		if err != nil {
			return err
		}
		c = made[0]
		c.Replaces = len(old) > 0
		return nil
	})
	return c, existing, err
}

// SameCards returns the cards of the kind and key the run's bot has, from any run, oldest first. A
// discarded one is left out when the run holds a message the owner sent after the discard. A run with no
// such message, such as a tidy or a routine, still gets it.
func (s *Store) SameCards(ctx context.Context, runID int64, kind, key string) ([]Card, error) {
	return s.cards(ctx, `WHERE c.kind = ? AND c.key = ?
		AND c.bot_id = (SELECT bot_id FROM runs WHERE id = ?)`+_notReasked, kind, key, runID, runID)
}

// SameRunCards is SameCards limited to the cards the run's own events started.
func (s *Store) SameRunCards(ctx context.Context, runID int64, kind, key string) ([]Card, error) {
	return s.cards(ctx, `WHERE c.kind = ? AND c.key = ?
		AND c.bot_id = (SELECT bot_id FROM runs WHERE id = ?)
		AND c.after_event IN (SELECT id FROM events WHERE run_id = ?)`, kind, key, runID, runID)
}

// MoveCard changes the bot's card from state from to state to, and returns it. moved is false,
// with the card as it is, when it was not in from: a second click finds it already answered. final
// and result are kept when "". A card that is no longer answered tells the bot by told, in the
// same transaction, as an event that rides its next message and starts no run, unless it applied
// without a click and ends done, failed or stale. ErrNoCard when the bot has no such card.
func (s *Store) MoveCard(ctx context.Context, botID, id int64, from, to, final, result string,
	told Told) (c Card, moved bool, err error) {
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		found, err := cards(ctx, tx, "WHERE c.bot_id = ? AND c.id = ?", botID, id)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return ErrNoCard
		}
		c = found[0]
		if c.State != from {
			return nil
		}
		c, err = move(ctx, tx, c, to, final, result, told)
		moved = true
		return err
	})
	return c, moved, err
}

// move updates the card's state; to anything but "answered" also stores the event that tells the
// bot. The tool's result already told it how a card that applied at once ended.
func move(ctx context.Context, tx *sql.Tx, c Card, to, final, result string,
	told Told) (Card, error) {
	_, err := tx.ExecContext(ctx, `UPDATE cards SET state = ?, final = COALESCE(NULLIF(?, ''), final),
		result = COALESCE(NULLIF(?, ''), result), updated_at = ? WHERE id = ?`,
		to, final, result, nowMs(), c.ID)
	if err != nil {
		return Card{}, fmt.Errorf("move card: %w", err)
	}
	c.State, c.Final, c.Result = to, cmp.Or(final, c.Final), cmp.Or(result, c.Result)
	if to == "answered" || c.Applied && (to == "done" || to == "failed" || to == "stale") {
		return c, nil
	}
	return c, tell(ctx, tx, "c", c, told)
}

// tell stores the event that tells the bot of the card. prefix keeps an Undo's apart from the card's
// own.
func tell(ctx context.Context, tx *sql.Tx, prefix string, c Card, told Told) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO events (bot_id, source, source_id, payload, created_at)
		SELECT bot_id, 'card', ?, json_object('text', ?), ? FROM cards WHERE id = ?`,
		prefix+strconv.FormatInt(c.ID, 10), told(c), nowMs(), c.ID)
	if err != nil {
		return fmt.Errorf("tell the bot of card: %w", err)
	}
	return nil
}

// endCard ends the bot's answered card as write says, in the same transaction as write's changes:
// its new state and result. A card that is not answered is returned as it is and write is not run.
func (s *Store) endCard(ctx context.Context, botID, id int64, told Told,
	write func(tx *sql.Tx) (to, result string, err error)) (c Card, err error) {
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		found, err := cards(ctx, tx, "WHERE c.bot_id = ? AND c.id = ?", botID, id)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return ErrNoCard
		}
		c = found[0]
		if c.State != "answered" {
			return nil
		}
		to, result, err := write(tx)
		if err != nil {
			return err
		}
		c, err = move(ctx, tx, c, to, "", result, told)
		return err
	})
	return c, err
}

// SetPersonaCard ends the bot's answered card by writing text as the persona and moving the card to
// done, in one transaction. A persona for which was is false is not the one the card saw: it is kept,
// and the card ends stale. When the bot had none, the same transaction adds the event that starts its
// first run on the job, which start is told. A card that is not answered is returned as it is.
// ErrNoCard when the bot has no such card.
func (s *Store) SetPersonaCard(ctx context.Context, botID, id int64, was func(persona string) bool,
	text, start string, told Told) (Card, error) {
	return s.endCard(ctx, botID, id, told, func(tx *sql.Tx) (string, string, error) {
		var persona string
		if err := tx.QueryRowContext(ctx, "SELECT persona FROM bots WHERE id = ?", botID).Scan(&persona); err != nil {
			return "", "", fmt.Errorf("read persona: %w", err)
		}
		if !was(persona) {
			return "stale", "the persona changed since", nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE bots SET persona = ? WHERE id = ?", text, botID); err != nil {
			return "", "", fmt.Errorf("set persona: %w", err)
		}
		if err := keepUndo(ctx, tx, id, persona, text); err != nil {
			return "", "", err
		}
		if strings.TrimSpace(persona) != "" { // a blank one is none, as for a run
			return "done", "", nil
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO events (bot_id, source, source_id, payload, created_at)
			VALUES (?, 'start', ?, json_object('text', ?), ?)`, botID, strconv.FormatInt(id, 10), start, nowMs())
		if err != nil {
			return "", "", fmt.Errorf("add start: %w", err)
		}
		return "done", "", nil
	})
}

// WaitCard makes a card that was to apply at once an ordinary one: it waits for a click, has no Undo
// and tells the bot how it ends.
func (s *Store) WaitCard(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM undos WHERE card_id = ?", id); err != nil {
		return fmt.Errorf("make card %d wait: %w", id, err)
	}
	return nil
}

// SetFileCard ends the bot's answered card of a file that is written as done, keeping the file as it
// was and as it is for an Undo. A card that is not answered is returned as it is. ErrNoCard when the
// bot has no such card.
func (s *Store) SetFileCard(ctx context.Context, botID, id int64, before, after string,
	told Told) (Card, error) {
	return s.endCard(ctx, botID, id, told, func(tx *sql.Tx) (string, string, error) {
		return "done", "", keepUndo(ctx, tx, id, before, after)
	})
}

// RunCards returns the cards of the kind the run's own events started, oldest first.
func (s *Store) RunCards(ctx context.Context, runID int64, kind string) ([]Card, error) {
	return s.cards(ctx, `WHERE c.kind = ? AND c.bot_id = (SELECT bot_id FROM runs WHERE id = ?)
		AND c.after_event IN (SELECT id FROM events WHERE run_id = ?)`, kind, runID, runID)
}

// PendingCards returns the bot's pending cards, oldest first.
func (s *Store) PendingCards(ctx context.Context, botID int64) ([]Card, error) {
	return s.cards(ctx, "WHERE c.bot_id = ? AND c.state = 'pending'", botID)
}

// WaitingOrDiscarded returns the cards of the kind that are pending, being applied or discarded by the
// owner, in every bot.
func (s *Store) WaitingOrDiscarded(ctx context.Context, kind string) ([]Card, error) {
	return s.cards(ctx, "WHERE c.kind = ? AND c.state IN ('pending', 'answered', 'discarded')", kind)
}

// AnsweredCards returns every card a click began and nothing finished, in every bot.
func (s *Store) AnsweredCards(ctx context.Context) ([]Card, error) {
	return s.cards(ctx, "WHERE c.state = 'answered'")
}

func (s *Store) cards(ctx context.Context, where string, args ...any) (out []Card, err error) {
	err = inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
		out, err = cards(ctx, tx, where, args...)
		return err
	})
	return out, err
}

// cards reads the cards where selects, oldest first.
func cards(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]Card, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+_cardColumns+
		" FROM cards c JOIN events e ON e.id = c.after_event LEFT JOIN undos u ON u.card_id = c.id "+
		where+" ORDER BY c.id", args...)
	if err != nil {
		return nil, fmt.Errorf("list cards: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Card
	for rows.Next() {
		var c Card
		var input string
		var at, updated int64
		err := rows.Scan(&c.ID, &c.Bot, &c.After, &c.Kind, &c.Key, &c.Channel, &c.Label, &c.ReplyTo, &c.Text,
			&c.Final, &input, &c.DraftID, &c.DraftHash, &c.State, &c.Result, &at, &updated, &c.Applied,
			&c.Undone)
		if err != nil {
			return nil, fmt.Errorf("scan card: %w", err)
		}
		c.Input, c.At, c.Updated = json.RawMessage(input), time.UnixMilli(at), time.UnixMilli(updated)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list cards: %w", err)
	}
	return out, nil
}

// Card returns the bot's card. ErrNoCard when it has none by this id.
func (s *Store) Card(ctx context.Context, botID, id int64) (Card, error) {
	found, err := s.cards(ctx, "WHERE c.bot_id = ? AND c.id = ?", botID, id)
	switch {
	case err != nil:
		return Card{}, err
	case len(found) == 0:
		return Card{}, ErrNoCard
	}
	return found[0], nil
}
