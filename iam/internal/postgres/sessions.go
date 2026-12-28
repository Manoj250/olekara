package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/iam/internal/postgres/queries"
	"github.com/Manoj250/olekara/libs/go/fault"
)

func sessionOf(row queries.Session) iam.Session {
	return iam.Session{
		ID: row.SessionID, UserID: row.UserID, DeviceID: row.DeviceID, DeviceName: row.DeviceName,
		TokenHash: [32]byte(row.TokenHash), CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt,
	}
}

// PutSession locks the user, so two logins from one device cannot both insert.
func (s *Store) PutSession(ctx context.Context, session iam.Session) (*iam.Session, error) {
	var replaced *iam.Session
	err := s.transact(ctx, func(tx *queries.Queries) error {
		if err := tx.LockUser(ctx, session.UserID); err != nil {
			return err
		}
		old, err := tx.DeleteDeviceSession(ctx, queries.DeleteDeviceSessionParams{
			UserID: session.UserID, DeviceID: session.DeviceID,
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			replaced = new(sessionOf(old))
			if err := tx.DeleteTokens(ctx, [][]byte{old.TokenHash}); err != nil {
				return err
			}
		}

		return insertSession(ctx, tx, session)
	})

	return replaced, err
}

func insertSession(ctx context.Context, tx *queries.Queries, session iam.Session) error {
	err := tx.InsertSession(ctx, queries.InsertSessionParams{
		UserID: session.UserID, DeviceID: session.DeviceID, SessionID: session.ID,
		DeviceName: session.DeviceName, TokenHash: session.TokenHash[:],
		CreatedAt: session.CreatedAt, ExpiresAt: session.ExpiresAt,
	})
	if err != nil {
		return err
	}

	return tx.InsertToken(ctx, queries.InsertTokenParams{
		TokenHash: session.TokenHash[:], UserID: session.UserID, DeviceID: session.DeviceID,
	})
}

// SessionByToken takes two lookups, because Citus keeps the two tables on different nodes.
func (s *Store) SessionByToken(ctx context.Context, tokenHash [32]byte) (iam.Session, error) {
	owner, err := s.TokenOwner(ctx, tokenHash[:])
	if err != nil {
		return iam.Session{}, orMissing(err, fault.ErrTokenInvalid)
	}
	row, err := s.DeviceSession(ctx, queries.DeviceSessionParams{
		UserID: owner.UserID, DeviceID: owner.DeviceID, TokenHash: tokenHash[:],
	})
	if err != nil {
		return iam.Session{}, orMissing(err, fault.ErrTokenInvalid)
	}

	return sessionOf(row), nil
}

func (s *Store) Sessions(
	ctx context.Context, userID uuid.UUID, now time.Time,
) ([]iam.Session, error) {
	rows, err := s.Queries.Sessions(ctx, queries.SessionsParams{UserID: userID, Now: now})

	return each(rows, sessionOf), typed(err)
}

func (s *Store) LiveSessions(
	ctx context.Context, ids []uuid.UUID, now time.Time,
) ([]uuid.UUID, error) {
	live, err := s.Queries.LiveSessions(ctx, queries.LiveSessionsParams{
		SessionIds: ids, Now: now,
	})

	return live, typed(err)
}

func (s *Store) DeleteSession(ctx context.Context, userID, sessionID uuid.UUID) error {
	return s.transact(ctx, func(tx *queries.Queries) error {
		tokenHash, err := tx.DeleteSession(ctx, queries.DeleteSessionParams{
			UserID: userID, SessionID: sessionID,
		})
		if err != nil {
			return orMissing(err, fault.ErrSessionNotFound)
		}

		return tx.DeleteTokens(ctx, [][]byte{tokenHash})
	})
}

func (s *Store) DeleteSessions(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	var deleted []uuid.UUID
	err := s.transact(ctx, func(tx *queries.Queries) error {
		rows, err := tx.DeleteSessions(ctx, userID)
		if err != nil {
			return err
		}
		tokens := make([][]byte, len(rows))
		for i, row := range rows {
			tokens[i] = row.TokenHash
			deleted = append(deleted, row.SessionID)
		}

		return tx.DeleteTokens(ctx, tokens)
	})

	return deleted, err
}

// DeleteExpired finds rows first, because Citus cannot limit a delete that spans nodes.
func (s *Store) DeleteExpired(ctx context.Context, now time.Time, limit int) (int, error) {
	var expired []uuid.UUID
	err := s.transact(ctx, func(tx *queries.Queries) error {
		var err error
		expired, err = tx.ExpiredSessions(ctx, queries.ExpiredSessionsParams{
			Now: now, Batch: int64(limit),
		})
		if err != nil {
			return err
		}
		tokens, err := tx.DeleteSessionsByID(ctx, expired)
		if err != nil {
			return err
		}

		return tx.DeleteTokens(ctx, tokens)
	})

	return len(expired), err
}
