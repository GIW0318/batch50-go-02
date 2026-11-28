package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrEmptyLine      = errors.New("empty line")
	ErrMalformedEntry = errors.New("malformed entry")
	ErrUnknownOption  = errors.New("unknown option")
	ErrDuplicateKey   = errors.New("duplicate key")
	ErrTooManyEntries = errors.New("too many entries")
	ErrTooManyOptions = errors.New("too many options")
	ErrCommandTooLong = errors.New("forced command too long")
	ErrUnknownKey     = errors.New("unknown key")
	ErrKeyNotFound    = errors.New("key not found")
	ErrSourceDenied   = errors.New("source denied")
	ErrCommandDenied  = errors.New("command denied")
	ErrBadSnapshot    = errors.New("bad snapshot")
)

// PolicyConfig carries the hard limits applied to every compiled policy.
type PolicyConfig struct {
	MaxEntries    int
	MaxOptions    int
	MaxCommandLen int
}

// KeyEntry is one parsed authorized_keys line.
type KeyEntry struct {
	Fingerprint string
	KeyType     string
	KeyMaterial string
	Comment     string
	Options     []string
}

// Options is the effective capability set of one key.
type Options struct {
	From              []string
	Command           string
	NoPTY             bool
	NoAgentForwarding bool
	NoX11Forwarding   bool
	NoPortForwarding  bool
	PermitOpen        []string
	PermitListen      []string
	Restrict          bool
}

// Policy is a compiled, indexed set of entries.
type Policy struct {
	Entries []KeyEntry
}

// Decision is the outcome of one authorization attempt.
type Decision struct {
	Allowed bool
	Reason  string
	Command string
}

// AuthorizedKeysPolicy parses and evaluates authorized_keys entries.
type AuthorizedKeysPolicy struct {
	cfg     PolicyConfig
	entries map[string]KeyEntry
	order   []string
}

func NewAuthorizedKeysPolicy(cfg PolicyConfig) *AuthorizedKeysPolicy {
	return &AuthorizedKeysPolicy{cfg: cfg}
}

func (p *AuthorizedKeysPolicy) ParseLine(line string) (KeyEntry, error) {
	return KeyEntry{}, errNotImplemented
}

func (p *AuthorizedKeysPolicy) Compile(entries []KeyEntry) (Policy, error) {
	return Policy{}, errNotImplemented
}

func (p *AuthorizedKeysPolicy) Authorize(fingerprint, sourceAddr, command string) (Decision, error) {
	return Decision{}, errNotImplemented
}

func (p *AuthorizedKeysPolicy) OptionsFor(fingerprint string) (Options, error) {
	return Options{}, errNotImplemented
}

func (p *AuthorizedKeysPolicy) CheckSource(fingerprint, sourceAddr string) error {
	return errNotImplemented
}

func (p *AuthorizedKeysPolicy) Revoke(fingerprint string) error {
	return errNotImplemented
}

func (p *AuthorizedKeysPolicy) Reload(entries []KeyEntry) error {
	return errNotImplemented
}

func (p *AuthorizedKeysPolicy) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (p *AuthorizedKeysPolicy) Restore(data []byte) error {
	return errNotImplemented
}

func (p *AuthorizedKeysPolicy) Entries() []KeyEntry {
	return nil
}

func (p *AuthorizedKeysPolicy) Count() int {
	return 0
}
