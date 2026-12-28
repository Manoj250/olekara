package iam

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/fault"
)

type Login struct {
	Username   string
	Password   string
	DeviceID   uuid.UUID
	DeviceName string
}

func (s *Service) SignUp(ctx context.Context, username, password string) (User, error) {
	if isGuessable(username, password) {
		return User{}, fault.ErrPasswordCommon
	}
	hash, err := s.passwords.hash(ctx, password)
	if err != nil {
		return User{}, err
	}
	user := User{ID: uuid.NewV7(), Username: username, PasswordHash: hash}

	return user, s.Store.CreateUser(ctx, user)
}

// LogIn returns the token once; only its hash is kept.
func (s *Service) LogIn(ctx context.Context, login Login) (string, Session, error) {
	user, err := s.authenticate(ctx, login)
	if err != nil {
		return "", Session{}, err
	}
	token, now := rand.Text(), s.now()
	session := Session{
		ID: uuid.NewV7(), UserID: user.ID, DeviceID: login.DeviceID, DeviceName: login.DeviceName,
		TokenHash: sha256.Sum256([]byte(token)), CreatedAt: now, ExpiresAt: now.Add(s.SessionTTL),
	}
	replaced, err := s.Store.PutSession(ctx, session)
	if err != nil {
		return "", Session{}, err
	}
	if replaced != nil {
		s.announceRevoked(ctx, user.ID, replaced.ID)
	}

	return token, session, nil
}

func (s *Service) authenticate(ctx context.Context, login Login) (User, error) {
	attempts, err := s.Store.CountLogin(ctx, login.Username, s.now().Truncate(s.LoginWindow))
	if err != nil {
		return User{}, err
	}
	if attempts > s.LoginAttempts {
		return User{}, fault.ErrLoginLimited
	}
	user, err := s.Store.UserByName(ctx, login.Username)
	if err != nil && !errors.Is(err, fault.ErrUserNotFound) {
		return User{}, err
	}
	matches, err := s.passwords.matches(ctx, login.Password, user.PasswordHash)
	if err == nil && !matches {
		err = fault.ErrCredentialsInvalid
	}

	return user, err
}

func (s *Service) Verify(ctx context.Context, token string) (Session, error) {
	session, err := s.Store.SessionByToken(ctx, sha256.Sum256([]byte(token)))
	if err == nil && !s.now().Before(session.ExpiresAt) {
		err = fault.ErrTokenInvalid
	}

	return session, err
}

func (s *Service) LogOut(ctx context.Context, userID, sessionID uuid.UUID) error {
	if err := s.Store.DeleteSession(ctx, userID, sessionID); err != nil {
		return err
	}
	s.announceRevoked(ctx, userID, sessionID)

	return nil
}

func (s *Service) LogOutEverywhere(ctx context.Context, userID uuid.UUID) error {
	sessions, err := s.Store.DeleteSessions(ctx, userID)
	s.announceRevoked(ctx, userID, sessions...)

	return err
}
