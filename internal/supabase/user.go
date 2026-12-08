package supabase

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const placeholderZeroUUID = "00000000-0000-0000-0000-000000000000"

// EnsureLocalUser resolves the active Supabase auth.users UUID (reading the first created user
// when currentUID is empty or placeholder) and ensures a user_settings row exists.
func EnsureLocalUser(ctx context.Context, pool *pgxpool.Pool, currentUID string) (string, string, error) {
	var uid, email string

	if currentUID == "" || currentUID == placeholderZeroUUID {
		err := pool.QueryRow(ctx, `
			SELECT id::text, COALESCE(email, '')
			FROM auth.users
			ORDER BY created_at ASC
			LIMIT 1
		`).Scan(&uid, &email)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", "", fmt.Errorf("nenhum usuário encontrado em auth.users; crie um usuário no painel do Supabase em Authentication -> Users")
			}
			return "", "", fmt.Errorf("falha ao consultar auth.users: %w", err)
		}
	} else {
		err := pool.QueryRow(ctx, `
			SELECT id::text, COALESCE(email, '')
			FROM auth.users
			WHERE id = $1::uuid
		`, currentUID).Scan(&uid, &email)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", "", fmt.Errorf("usuário LOCAL_USER_ID (%s) não encontrado em auth.users", currentUID)
			}
			return "", "", fmt.Errorf("falha ao validar LOCAL_USER_ID em auth.users: %w", err)
		}
	}

	_, err := pool.Exec(ctx, `
		INSERT INTO public.user_settings (user_id)
		VALUES ($1::uuid)
		ON CONFLICT (user_id) DO NOTHING
	`, uid)
	if err != nil {
		return "", "", fmt.Errorf("falha ao garantir user_settings para %s: %w", uid, err)
	}

	return uid, email, nil
}
