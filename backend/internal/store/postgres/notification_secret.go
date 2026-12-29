package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

func (s *Store) decryptNotificationChannelSecrets(ctx context.Context, channels []domain.NotificationChannel) error {
	for i := range channels {
		if err := s.decryptNotificationChannelSecret(ctx, &channels[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) decryptNotificationChannelSecret(ctx context.Context, ch *domain.NotificationChannel) error {
	if ch == nil || !strings.HasPrefix(ch.Secret, store.SecretBoxPrefix) {
		return nil
	}
	plain, err := s.decryptNotificationSecret(ctx, ch.Secret)
	if err != nil {
		return fmt.Errorf("decrypt notification channel %s secret: %w", ch.ID, err)
	}
	ch.Secret = plain
	ch.HasSecret = plain != ""
	return nil
}

func (s *Store) getNotificationSecretKey(ctx context.Context) (string, error) {
	s.secretKeyMu.Lock()
	cached := s.notificationSecretKey
	s.secretKeyMu.Unlock()
	if cached != "" {
		return cached, nil
	}
	key, err := s.GetOrCreateSystemSecret(ctx, store.NotificationSecretMasterKeyName, store.GenerateRandomSecretKey)
	if err != nil {
		return "", err
	}
	s.secretKeyMu.Lock()
	s.notificationSecretKey = key
	s.secretKeyMu.Unlock()
	return key, nil
}

func (s *Store) encryptNotificationSecret(ctx context.Context, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	key, err := s.getNotificationSecretKey(ctx)
	if err != nil {
		return "", err
	}
	return store.EncryptAtRest(key, plaintext)
}

func (s *Store) decryptNotificationSecret(ctx context.Context, stored string) (string, error) {
	if stored == "" || !strings.HasPrefix(stored, store.SecretBoxPrefix) {
		return stored, nil
	}
	key, err := s.getNotificationSecretKey(ctx)
	if err != nil {
		return "", err
	}
	return store.DecryptAtRest(key, stored)
}
