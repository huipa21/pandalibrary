package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

type roleChangeCall struct {
	userID int64
	role   string
}

// recordingRoleNotifier captures the notifications the service emits inside the
// administrative update transaction.
type recordingRoleNotifier struct {
	calls []roleChangeCall
	err   error
}

func (n *recordingRoleNotifier) NotifyRoleChanged(_ context.Context, _ *sql.Tx, userID int64, role string) error {
	n.calls = append(n.calls, roleChangeCall{userID: userID, role: role})
	return n.err
}

func TestAdminRoleChangeNotifiesAffectedUser(t *testing.T) {
	service, _, actor := adminTestService(t)
	target := adminCreate(t, service, actor, "reader", "user")
	notifier := &recordingRoleNotifier{}
	service.SetRoleNotifier(notifier)

	updated, err := service.AdminUpdateUser(t.Context(), actor.Token, target.ID, AdminUserPatch{Role: pointer("admin")})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Role != "admin" {
		t.Fatalf("updated role = %q, want admin", updated.Role)
	}
	if len(notifier.calls) != 1 {
		t.Fatalf("notifications = %d, want 1: %+v", len(notifier.calls), notifier.calls)
	}
	if call := notifier.calls[0]; call.userID != target.ID || call.role != "admin" {
		t.Fatalf("notification = %+v, want user %d role admin", call, target.ID)
	}
}

func TestAdminProfileOnlyUpdateDoesNotNotify(t *testing.T) {
	service, _, actor := adminTestService(t)
	target := adminCreate(t, service, actor, "reader", "user")
	notifier := &recordingRoleNotifier{}
	service.SetRoleNotifier(notifier)

	if _, err := service.AdminUpdateUser(t.Context(), actor.Token, target.ID, AdminUserPatch{
		DisplayName: pointer("Renamed Reader"),
		Email:       pointer("reader@example.com"),
	}); err != nil {
		t.Fatal(err)
	}
	if len(notifier.calls) != 0 {
		t.Fatalf("notifications = %d, want 0: %+v", len(notifier.calls), notifier.calls)
	}
}

func TestAdminRoleChangeWithDisableDoesNotNotify(t *testing.T) {
	service, _, actor := adminTestService(t)
	target := adminCreate(t, service, actor, "reader", "user")
	notifier := &recordingRoleNotifier{}
	service.SetRoleNotifier(notifier)

	updated, err := service.AdminUpdateUser(t.Context(), actor.Token, target.ID, AdminUserPatch{
		Role:     pointer("admin"),
		Disabled: pointer(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Role != "admin" || !updated.Disabled {
		t.Fatalf("updated user = %+v, want disabled admin", updated)
	}
	if len(notifier.calls) != 0 {
		t.Fatalf("notifications = %d, want 0: %+v", len(notifier.calls), notifier.calls)
	}
}

func TestAdminRoleChangeNotificationFailureRollsBack(t *testing.T) {
	service, _, actor := adminTestService(t)
	target := adminCreate(t, service, actor, "reader", "user")
	notifier := &recordingRoleNotifier{err: errors.New("test notification failure")}
	service.SetRoleNotifier(notifier)

	_, err := service.AdminUpdateUser(t.Context(), actor.Token, target.ID, AdminUserPatch{Role: pointer("admin")})
	if err == nil {
		t.Fatal("role change ignored the notification failure")
	}
	if !strings.Contains(err.Error(), "notify role change") {
		t.Fatalf("error = %v, want a wrapped role-change notification failure", err)
	}
	if len(notifier.calls) != 1 {
		t.Fatalf("notifications = %d, want 1: %+v", len(notifier.calls), notifier.calls)
	}
	current, err := service.AdminGetUser(t.Context(), actor.Token, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Role != "user" {
		t.Fatalf("role = %q after failed notification, want the change rolled back to user", current.Role)
	}
}
