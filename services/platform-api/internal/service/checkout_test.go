package service_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"testing"

	"platform-api/internal/domain"
	"platform-api/internal/service"
)

// Checkout (DEC-039) is for the people who work on the application: its
// owners, co-owners and contributors, of it or its dev copy. Administrators
// and approvers, who can read the history, can't check it out.
func TestCheckoutIsForCoworkersOnly(t *testing.T) {
	f := newSourceFixture(t)
	ctx := context.Background()
	for _, who := range []domain.User{f.owner, f.copyOwner} {
		res, err := f.svc.Checkout(ctx, who, f.parentID, "")
		if err != nil {
			t.Fatalf("%s: %v", who.Email, err)
		}
		res.Archive.Close()
	}
	for _, who := range []domain.User{f.admin, f.approver, f.stranger, {ID: "u-gone", Email: "gone@sti-th.com"},
		{ID: "u-copyonly", Email: "copyonly@sti-th.com"}} {
		if _, err := f.svc.Checkout(ctx, who, f.parentID, ""); !errors.Is(err, service.ErrNotACoworker) {
			t.Errorf("%s: want ErrNotACoworker, got %v", who.Email, err)
		}
		if _, err := f.svc.Checkout(ctx, who, f.parentID, f.prodBuild); !errors.Is(err, service.ErrNotACoworker) {
			t.Errorf("%s with a build id: want ErrNotACoworker, got %v", who.Email, err)
		}
	}
}

func TestCheckoutTakesTheNewestSuccessfulKeptBuild(t *testing.T) {
	f := newSourceFixture(t)
	ctx := context.Background()
	// The dev copy's build is newer but failed; the old one isn't kept.
	res, err := f.svc.Checkout(ctx, f.copyOwner, f.copyID, "")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Archive)
	res.Archive.Close()
	want := fmt.Sprintf("%x", sha256.Sum256([]byte("archive of "+f.prodBuild)))
	if res.Build.ID != f.prodBuild || string(body) != "archive of "+f.prodBuild || res.SHA256 != want {
		t.Fatalf("got build %s, %q, sha %s", res.Build.ID, body, res.SHA256)
	}
	if res.ApplicationID != f.parentID || res.ApplicationName != "leave" || res.DevCopy || res.Size != int64(len(body)) {
		t.Errorf("result: %+v", res)
	}
	if len(res.Deployments) != 1 || res.Deployments[0].Environment != domain.EnvironmentProduction {
		t.Errorf("deployments: %+v", res.Deployments)
	}
}

func TestCheckoutOfAChosenBuild(t *testing.T) {
	f := newSourceFixture(t)
	ctx := context.Background()
	res, err := f.svc.Checkout(ctx, f.owner, f.parentID, f.devBuild)
	if err != nil {
		t.Fatalf("the dev copy's build, chosen: %v", err)
	}
	res.Archive.Close()
	if !res.DevCopy || res.ApplicationID != f.parentID {
		t.Errorf("result: %+v", res)
	}
	for _, b := range []string{f.oldBuild, f.otherBuild, "../../etc/passwd"} {
		if _, err := f.svc.Checkout(ctx, f.owner, f.parentID, b); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: want ErrNotFound, got %v", b, err)
		}
	}
}
