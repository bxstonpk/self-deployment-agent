package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// An administrator's concern about an application (DEC-034, migration
// 0033): something seen in Analytics that its owners should fix. Advisory
// ones are for the employee to schedule; blocking ones refuse production
// deployments until an owner says it is fixed or an administrator closes
// it. Dev is never blocked.

type ConcernSeverity string

const (
	ConcernAdvisory ConcernSeverity = "advisory"
	ConcernBlocking ConcernSeverity = "blocking"
)

type ConcernStatus string

const (
	ConcernOpen         ConcernStatus = "open"
	ConcernAcknowledged ConcernStatus = "acknowledged"
	ConcernFixed        ConcernStatus = "fixed"
	ConcernClosed       ConcernStatus = "closed"
)

// Active is whether the concern still wants something from the owners.
func (s ConcernStatus) Active() bool { return s == ConcernOpen || s == ConcernAcknowledged }

const NotificationAdminConcern NotificationCategory = "admin_concern"

type AdminConcern struct {
	ID              string
	ApplicationID   string
	ApplicationName string
	Severity        ConcernSeverity
	Status          ConcernStatus
	Title           string
	Detail          string
	Environment     string
	Service         string
	Method          string
	Route           string
	Evidence        string

	RaisedBy      string
	RaisedByEmail string
	RaisedAt      time.Time

	AcknowledgedByEmail string
	AcknowledgedAt      *time.Time
	FixedByEmail        string
	FixedAt             *time.Time
	FixNote             string
	ClosedByEmail       string
	ClosedAt            *time.Time
	CloseNote           string
	UpdatedAt           time.Time
}

// Where is "GET /api/orders/:id (production)", or "" when the concern
// isn't about one route.
func (c AdminConcern) Where() string {
	if c.Route == "" {
		return ""
	}
	path := c.Route // starts with "/" (Normalize)
	if c.Service != "" {
		path = "/" + c.Service + path
	}
	w := strings.TrimSpace(c.Method + " " + path)
	if c.Environment != "" {
		w += " (" + c.Environment + ")"
	}
	return w
}

// NewAdminConcern is what an administrator raises.
type NewAdminConcern struct {
	Severity    ConcernSeverity
	Title       string
	Detail      string
	Environment string
	Service     string
	Method      string
	Route       string
	Evidence    string
}

const (
	maxConcernTitle    = 200
	maxConcernDetail   = 4000
	maxConcernEvidence = 1000
	maxConcernNote     = 1000
)

// Normalize trims the fields and checks them.
func (n NewAdminConcern) Normalize() (NewAdminConcern, error) {
	n.Title = strings.TrimSpace(n.Title)
	n.Detail = strings.TrimSpace(n.Detail)
	n.Evidence = strings.TrimSpace(n.Evidence)
	n.Environment = strings.TrimSpace(n.Environment)
	n.Service = strings.Trim(strings.TrimSpace(n.Service), "/")
	n.Method = strings.ToUpper(strings.TrimSpace(n.Method))
	n.Route = strings.TrimSpace(n.Route)
	if n.Severity == "" {
		n.Severity = ConcernAdvisory
	}
	switch {
	case n.Severity != ConcernAdvisory && n.Severity != ConcernBlocking:
		return n, ErrConcernSeverity
	case n.Title == "":
		return n, ErrConcernTitleRequired
	case len(n.Title) > maxConcernTitle || len(n.Detail) > maxConcernDetail || len(n.Evidence) > maxConcernEvidence:
		return n, ErrConcernTooLong
	case n.Environment != "" && n.Environment != string(EnvironmentDev) && n.Environment != string(EnvironmentProduction):
		return n, ErrInvalidEnvironment
	}
	if n.Route != "" && !strings.HasPrefix(n.Route, "/") {
		n.Route = "/" + n.Route
	}
	return n, nil
}

// NormalizeConcernNote trims a fix or close note and checks its length.
func NormalizeConcernNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if len(note) > maxConcernNote {
		return "", ErrConcernTooLong
	}
	return note, nil
}

var (
	ErrConcernSeverity      = errors.New(`severity must be "advisory" or "blocking"`)
	ErrConcernTitleRequired = errors.New("a concern needs a title")
	ErrConcernTooLong       = errors.New("title up to 200 characters, detail 4000, evidence and notes 1000")
	ErrConcernFixNote       = errors.New("say what was fixed: a note is required")
	// ErrConcernTransition: e.g. acknowledging one already fixed, or
	// reopening one that is still open.
	ErrConcernTransition = errors.New("the concern isn't in a state that allows this")
	// ErrBlockingConcerns is wrapped by BlockingConcernsError.
	ErrBlockingConcerns = errors.New("a platform administrator has a blocking concern about this application")
)

// BlockingConcernsError refuses a production deployment and lists what
// blocks it, so the employee (and their AI) know what to fix.
type BlockingConcernsError struct {
	Concerns []AdminConcern
}

func (e *BlockingConcernsError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s; production deployments are refused until an owner marks it fixed or an administrator closes it (dev is not blocked):", ErrBlockingConcerns)
	for _, c := range e.Concerns {
		fmt.Fprintf(&b, " [%s] %s", c.ID, c.Title)
		if w := c.Where(); w != "" {
			fmt.Fprintf(&b, " at %s", w)
		}
		b.WriteString(";")
	}
	return strings.TrimSuffix(b.String(), ";")
}

func (e *BlockingConcernsError) Unwrap() error { return ErrBlockingConcerns }
