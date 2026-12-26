package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Working together on an application (DEC-040, migration 0038): the
// people who work on it (its active owners, co-owners and contributors)
// pass requests to each other, are told when one of them deploys a newer
// version, and can't deploy over a version they haven't brought into
// their own folder first.

const NotificationCoworking NotificationCategory = "coworking"

const (
	AuditActionRequestRaise   AuditAction = "request.raise"
	AuditActionRequestStart   AuditAction = "request.start"
	AuditActionRequestDone    AuditAction = "request.done"
	AuditActionRequestDismiss AuditAction = "request.dismiss"
	AuditActionRequestReopen  AuditAction = "request.reopen"
)

type RequestStatus string

const (
	RequestOpen       RequestStatus = "open"
	RequestInProgress RequestStatus = "in_progress"
	RequestDone       RequestStatus = "done"
	RequestDismissed  RequestStatus = "dismissed"
)

// Active is whether the request still wants something done.
func (s RequestStatus) Active() bool { return s == RequestOpen || s == RequestInProgress }

// AppRequest is one request between co-workers.
type AppRequest struct {
	ID              string
	ApplicationID   string
	ApplicationName string
	Status          RequestStatus
	Title           string
	Detail          string
	Page            string

	RaisedBy      string
	RaisedByEmail string
	RaisedAt      time.Time
	AssigneeID    string // "" is anyone
	AssigneeEmail string

	StartedByEmail  string
	StartedAt       *time.Time
	ResolvedByEmail string
	ResolvedAt      *time.Time
	ResolutionNote  string
	UpdatedAt       time.Time
}

// NewAppRequest is what a co-worker raises.
type NewAppRequest struct {
	Title         string
	Detail        string
	Page          string
	AssigneeEmail string
}

const (
	maxRequestTitle  = 200
	maxRequestDetail = 4000
	maxRequestPage   = 500
	maxRequestNote   = 1000
)

// Normalize trims the fields and checks them.
func (n NewAppRequest) Normalize() (NewAppRequest, error) {
	n.Title = strings.TrimSpace(n.Title)
	n.Detail = strings.TrimSpace(n.Detail)
	n.Page = strings.TrimSpace(n.Page)
	n.AssigneeEmail = strings.ToLower(strings.TrimSpace(n.AssigneeEmail))
	switch {
	case n.Title == "":
		return n, ErrRequestTitleRequired
	case len(n.Title) > maxRequestTitle || len(n.Detail) > maxRequestDetail || len(n.Page) > maxRequestPage:
		return n, ErrRequestTooLong
	}
	return n, nil
}

// NormalizeRequestNote trims a note and checks its length.
func NormalizeRequestNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if len(note) > maxRequestNote {
		return "", ErrRequestTooLong
	}
	return note, nil
}

var (
	ErrRequestTitleRequired = errors.New("a request needs a title")
	ErrRequestTooLong       = errors.New("title up to 200 characters, detail 4000, page 500, notes 1000")
	ErrRequestNoteRequired  = errors.New("say what was done (done) or why not (dismissed): a note is required")
	ErrRequestStatus        = errors.New(`status is "in_progress", "done", "dismissed" or "open" (reopen)`)
	ErrRequestTransition    = errors.New("the request isn't in a state that allows this")
	// ErrAssigneeNotCoworker: a request can only be for someone who works
	// on the application.
	ErrAssigneeNotCoworker = errors.New("the request can only be for one of the application's owners, co-owners or contributors")
)

// HeadBuild is the newest version of an application: its newest
// successful build, of it or of its dev copy, whose source is kept.
type HeadBuild struct {
	BuildID         string
	ApplicationName string // the application or its dev copy, whichever was built
	DevCopy         bool
	By              string // email
	ByUserID        string
	At              time.Time
}

// Stale-version refusals of a build (DEC-040).
var (
	// ErrNewerVersion wraps StaleBaseError.
	ErrNewerVersion = errors.New("a newer version was deployed")
	// ErrUnknownBase: the build named as the starting point isn't one of
	// this application's (or its dev copy's) successful builds.
	ErrUnknownBase = errors.New("the version this folder started from isn't one of this application's successful builds")
)

// StaleBaseError refuses a build that would replace a co-worker's newer
// version without bringing it in.
type StaleBaseError struct {
	ApplicationName string
	Head            HeadBuild
	// Building: the newer version is still being built, not yet deployed.
	Building bool
	// NoBase: the upload didn't say which version it started from.
	NoBase bool
}

func (e *StaleBaseError) Error() string {
	when := e.Head.At.UTC().Format("2006-01-02 15:04 UTC")
	short := e.Head.BuildID
	if len(short) > 8 {
		short = short[:8]
	}
	switch {
	case e.Building:
		return fmt.Sprintf("%s is building a new version of %s right now (build %s, started %s). Wait for it to finish, bring "+
			"their changes into your folder (sync_application), then deploy again; deploying now would replace their work.",
			e.Head.By, e.ApplicationName, short, when)
	case e.NoBase:
		return fmt.Sprintf("%s deployed the newest version of %s (build %s, %s), and this upload doesn't say which version it "+
			"started from. Bring their changes into your folder first (sync_application), then deploy again; deploying now "+
			"could replace their work.", e.Head.By, e.ApplicationName, short, when)
	default:
		return fmt.Sprintf("%s deployed a newer version of %s (build %s, %s) after the one your folder started from. Bring "+
			"their changes into your folder first (sync_application), then deploy again; deploying now would replace their work.",
			e.Head.By, e.ApplicationName, short, when)
	}
}

func (e *StaleBaseError) Unwrap() error { return ErrNewerVersion }
