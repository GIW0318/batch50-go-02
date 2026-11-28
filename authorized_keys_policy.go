package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
)

var (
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

type AuthorizedKeysPolicy struct {
	mu    sync.RWMutex
	state policyState
}

type policyState struct {
	cfg   PolicyConfig
	keys  map[string]compiledKey
	order []string
}

type compiledKey struct {
	entry           KeyEntry
	opts            Options
	source          sourceRule
	commandSet      bool
	commandConflict bool
}

type sourceRule struct {
	any    bool
	tokens []sourceToken
}

type sourceToken struct {
	raw      string
	prefix   netip.Prefix
	wildcard bool
}

type normalizedEntry struct {
	entry  KeyEntry
	parsed parsedEntry
}

type parsedEntry struct {
	opts            Options
	source          sourceRule
	fromSet         bool
	commandValues   []string
	commandSet      bool
	commandConflict bool
	permitOpenSet   bool
	permitListenSet bool
}

func NewAuthorizedKeysPolicy(cfg PolicyConfig) *AuthorizedKeysPolicy {
	return &AuthorizedKeysPolicy{
		state: policyState{
			cfg:  cfg,
			keys: make(map[string]compiledKey),
		},
	}
}

func (p *AuthorizedKeysPolicy) ParseLine(line string) (KeyEntry, error) {
	if strings.TrimSpace(line) == "" {
		return KeyEntry{}, ErrEmptyLine
	}
	if strings.HasPrefix(strings.TrimSpace(line), "#") {
		return KeyEntry{}, ErrMalformedEntry
	}

	fields, err := splitQuotedFields(line)
	if err != nil {
		return KeyEntry{}, ErrMalformedEntry
	}
	if len(fields) == 0 {
		return KeyEntry{}, ErrEmptyLine
	}

	var optionSegments []string
	if looksLikeOptionField(fields) {
		optionSegments, err = splitOptionSegments(fields[0])
		if err != nil {
			return KeyEntry{}, ErrMalformedEntry
		}
		fields = fields[1:]
	}

	if len(fields) < 2 || fields[0] == "" || fields[1] == "" || !isKeyTypeToken(fields[0]) {
		return KeyEntry{}, ErrMalformedEntry
	}

	comment := strings.Join(fields[2:], " ")
	if _, err := parseEntryOptions(optionSegments); err != nil {
		return KeyEntry{}, err
	}

	keyType := fields[0]
	material := fields[1]
	return KeyEntry{
		Fingerprint: fingerprintMaterial(material),
		KeyType:     keyType,
		KeyMaterial: material,
		Comment:     comment,
		Options:     cloneStrings(optionSegments),
	}, nil
}

func (p *AuthorizedKeysPolicy) Compile(entries []KeyEntry) (Policy, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	state, err := buildState(p.state.cfg, entries, false)
	if err != nil {
		return Policy{}, err
	}
	p.state = state
	return Policy{Entries: state.entriesCopy()}, nil
}

func (p *AuthorizedKeysPolicy) Authorize(fingerprint, sourceAddr, command string) (Decision, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	key, ok := p.state.keys[fingerprint]
	if !ok {
		return denied(ErrUnknownKey), ErrUnknownKey
	}
	if key.commandConflict {
		return denied(ErrCommandDenied), ErrCommandDenied
	}
	if err := checkSourceRule(key.source, sourceAddr); err != nil {
		return denied(err), err
	}
	if key.commandSet && command != key.opts.Command {
		return denied(ErrCommandDenied), ErrCommandDenied
	}

	return Decision{Allowed: true, Reason: "allowed", Command: key.opts.Command}, nil
}

func (p *AuthorizedKeysPolicy) OptionsFor(fingerprint string) (Options, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	key, ok := p.state.keys[fingerprint]
	if !ok {
		return Options{}, ErrUnknownKey
	}
	if key.commandConflict {
		return Options{}, ErrCommandDenied
	}
	return cloneOptions(key.opts), nil
}

func (p *AuthorizedKeysPolicy) CheckSource(fingerprint, sourceAddr string) error {
	p.mu.RLock()
	defer p.mu.RUnlock()

	key, ok := p.state.keys[fingerprint]
	if !ok {
		return ErrUnknownKey
	}
	if key.commandConflict {
		return ErrCommandDenied
	}
	return checkSourceRule(key.source, sourceAddr)
}

func (p *AuthorizedKeysPolicy) Revoke(fingerprint string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, ok := p.state.keys[fingerprint]; !ok {
		return ErrKeyNotFound
	}

	delete(p.state.keys, fingerprint)
	order := make([]string, 0, len(p.state.order)-1)
	for _, current := range p.state.order {
		if current != fingerprint {
			order = append(order, current)
		}
	}
	p.state.order = order
	return nil
}

func (p *AuthorizedKeysPolicy) Reload(entries []KeyEntry) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	state, err := buildState(p.state.cfg, entries, false)
	if err != nil {
		return err
	}
	p.state = state
	return nil
}

func (p *AuthorizedKeysPolicy) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	entries := p.state.entriesCopy()
	order := cloneStrings(p.state.order)
	index := make(map[string]int, len(order))
	keys := make([]snapshotKey, 0, len(order))
	for i, fingerprint := range order {
		index[fingerprint] = i
		key, ok := p.state.keys[fingerprint]
		if !ok {
			return nil, ErrBadSnapshot
		}
		sources := make([]snapshotSource, 0, len(key.source.tokens))
		for _, token := range key.source.tokens {
			source := snapshotSource{Raw: token.raw, Wildcard: token.wildcard}
			if !token.wildcard {
				source.Prefix = token.prefix.String()
			}
			sources = append(sources, source)
		}
		keys = append(keys, snapshotKey{
			Options:         cloneOptions(key.opts),
			SourceAny:       key.source.any,
			Sources:         sources,
			CommandSet:      key.commandSet,
			CommandConflict: key.commandConflict,
		})
	}

	payload := snapshotPayload{
		Version: snapshotVersion,
		Config:  p.state.cfg,
		Entries: entries,
		Order:   order,
		Index:   index,
		Keys:    keys,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payloadBytes)
	envelope := snapshotEnvelope{
		Format:   snapshotFormat,
		Version:  snapshotVersion,
		Payload:  payloadBytes,
		Checksum: hex.EncodeToString(sum[:]),
	}
	return json.Marshal(envelope)
}

func (p *AuthorizedKeysPolicy) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return badSnapshot(err)
	}
	if envelope.Format != snapshotFormat || envelope.Version != snapshotVersion {
		return badSnapshot(errors.New("unsupported snapshot format"))
	}
	checksum, err := hex.DecodeString(envelope.Checksum)
	if err != nil {
		return badSnapshot(err)
	}
	sum := sha256.Sum256(envelope.Payload)
	if len(checksum) != len(sum) {
		return badSnapshot(errors.New("checksum length mismatch"))
	}
	for i := range checksum {
		if checksum[i] != sum[i] {
			return badSnapshot(errors.New("checksum mismatch"))
		}
	}

	var payload snapshotPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return badSnapshot(err)
	}
	if payload.Version != snapshotVersion {
		return badSnapshot(errors.New("unsupported payload version"))
	}
	if len(payload.Entries) != len(payload.Order) ||
		len(payload.Order) != len(payload.Index) ||
		len(payload.Order) != len(payload.Keys) {
		return badSnapshot(errors.New("snapshot dimensions do not match"))
	}
	if len(payload.Order) > payload.Config.MaxEntries {
		return badSnapshot(ErrTooManyEntries)
	}
	for i, fingerprint := range payload.Order {
		if payload.Entries[i].Fingerprint != fingerprint || payload.Index[fingerprint] != i {
			return badSnapshot(errors.New("snapshot index does not match entries"))
		}
		if payload.Entries[i].KeyType == "" || payload.Entries[i].KeyMaterial == "" {
			return badSnapshot(ErrMalformedEntry)
		}
		if fingerprintMaterial(payload.Entries[i].KeyMaterial) != fingerprint {
			return badSnapshot(errors.New("snapshot fingerprint does not match key"))
		}
		if len(payload.Keys[i].Options.Command) > payload.Config.MaxCommandLen {
			return badSnapshot(ErrCommandTooLong)
		}
	}
	for fingerprint, index := range payload.Index {
		if index < 0 || index >= len(payload.Order) || payload.Order[index] != fingerprint {
			return badSnapshot(errors.New("snapshot index is corrupt"))
		}
	}

	keys := make(map[string]compiledKey, len(payload.Order))
	for i, fingerprint := range payload.Order {
		snapshot := payload.Keys[i]
		rule := sourceRule{any: snapshot.SourceAny}
		for _, source := range snapshot.Sources {
			if source.Raw == "" {
				return badSnapshot(errors.New("empty source rule"))
			}
			token := sourceToken{raw: source.Raw, wildcard: source.Wildcard}
			if !source.Wildcard {
				prefix, err := netip.ParsePrefix(source.Prefix)
				if err != nil {
					return badSnapshot(err)
				}
				token.prefix = normalizePrefix(prefix)
			}
			rule.tokens = append(rule.tokens, token)
		}
		opts := cloneOptions(snapshot.Options)
		opts.From = rule.display()
		keys[fingerprint] = compiledKey{
			entry:           cloneEntry(payload.Entries[i]),
			opts:            opts,
			source:          rule,
			commandSet:      snapshot.CommandSet,
			commandConflict: snapshot.CommandConflict,
		}
	}

	state := policyState{cfg: payload.Config, keys: keys, order: cloneStrings(payload.Order)}
	p.mu.Lock()
	p.state = state
	p.mu.Unlock()
	return nil
}

func (p *AuthorizedKeysPolicy) Entries() []KeyEntry {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.state.entriesCopy()
}

func (p *AuthorizedKeysPolicy) Count() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.state.order)
}

func buildState(cfg PolicyConfig, entries []KeyEntry, allowEmpty bool) (policyState, error) {
	if len(entries) == 0 {
		if allowEmpty {
			return policyState{cfg: cfg, keys: make(map[string]compiledKey)}, nil
		}
		return policyState{}, fmt.Errorf("%w: policy has no entries", ErrMalformedEntry)
	}
	if len(entries) > cfg.MaxEntries {
		return policyState{}, ErrTooManyEntries
	}

	groups := make(map[string][]normalizedEntry)
	order := make([]string, 0, len(entries))
	for _, input := range entries {
		entry, err := canonicalEntry(input)
		if err != nil {
			return policyState{}, err
		}
		if len(entry.Options) > cfg.MaxOptions {
			return policyState{}, ErrTooManyOptions
		}
		parsed, err := parseEntryOptions(entry.Options)
		if err != nil {
			return policyState{}, err
		}
		for _, command := range parsed.commandValues {
			if len(command) > cfg.MaxCommandLen {
				return policyState{}, ErrCommandTooLong
			}
		}
		if _, exists := groups[entry.Fingerprint]; !exists {
			order = append(order, entry.Fingerprint)
		}
		groups[entry.Fingerprint] = append(groups[entry.Fingerprint], normalizedEntry{
			entry:  entry,
			parsed: parsed,
		})
	}

	keys := make(map[string]compiledKey, len(order))
	for _, fingerprint := range order {
		group := groups[fingerprint]
		for i := 0; i < len(group); i++ {
			for j := i + 1; j < len(group); j++ {
				if sameRecord(group[i].entry, group[j].entry) {
					return policyState{}, ErrDuplicateKey
				}
			}
		}
		key, err := mergeGroup(group)
		if err != nil {
			return policyState{}, err
		}
		keys[fingerprint] = key
	}

	return policyState{cfg: cfg, keys: keys, order: order}, nil
}

func canonicalEntry(input KeyEntry) (KeyEntry, error) {
	if input.KeyType == "" || input.KeyMaterial == "" {
		return KeyEntry{}, ErrMalformedEntry
	}
	fingerprint := fingerprintMaterial(input.KeyMaterial)

	entry := cloneEntry(input)
	entry.Fingerprint = fingerprint
	return entry, nil
}

func sameRecord(a, b KeyEntry) bool {
	if a.KeyType != b.KeyType || a.KeyMaterial != b.KeyMaterial {
		return false
	}
	if len(a.Options) != len(b.Options) {
		return false
	}
	for i := range a.Options {
		if a.Options[i] != b.Options[i] {
			return false
		}
	}
	return true
}

func mergeGroup(group []normalizedEntry) (compiledKey, error) {
	first := group[0]
	result := compiledKey{
		entry:           cloneEntry(first.entry),
		opts:            cloneOptions(first.parsed.opts),
		source:          cloneSourceRule(first.parsed.source),
		commandSet:      first.parsed.commandSet,
		commandConflict: first.parsed.commandConflict,
	}
	commands := cloneStrings(first.parsed.commandValues)
	permitOpen := cloneStrings(first.parsed.opts.PermitOpen)
	permitOpenSet := first.parsed.permitOpenSet
	permitListen := cloneStrings(first.parsed.opts.PermitListen)
	permitListenSet := first.parsed.permitListenSet

	for _, current := range group[1:] {
		result.source = intersectSourceRules(result.source, current.parsed.source)
		result.opts.NoPTY = result.opts.NoPTY || current.parsed.opts.NoPTY
		result.opts.NoAgentForwarding = result.opts.NoAgentForwarding || current.parsed.opts.NoAgentForwarding
		result.opts.NoX11Forwarding = result.opts.NoX11Forwarding || current.parsed.opts.NoX11Forwarding
		result.opts.NoPortForwarding = result.opts.NoPortForwarding || current.parsed.opts.NoPortForwarding
		result.opts.Restrict = result.opts.Restrict || current.parsed.opts.Restrict
		result.commandConflict = result.commandConflict || current.parsed.commandConflict
		commands = append(commands, current.parsed.commandValues...)

		if current.parsed.permitOpenSet {
			if !permitOpenSet {
				permitOpen = cloneStrings(current.parsed.opts.PermitOpen)
				permitOpenSet = true
			} else {
				permitOpen = intersectStrings(permitOpen, current.parsed.opts.PermitOpen)
			}
		}
		if current.parsed.permitListenSet {
			if !permitListenSet {
				permitListen = cloneStrings(current.parsed.opts.PermitListen)
				permitListenSet = true
			} else {
				permitListen = intersectStrings(permitListen, current.parsed.opts.PermitListen)
			}
		}
	}

	distinctCommands := make(map[string]struct{})
	for _, command := range commands {
		distinctCommands[command] = struct{}{}
	}
	if len(distinctCommands) > 1 {
		result.commandConflict = true
	}
	if len(distinctCommands) == 0 {
		result.commandSet = false
		result.opts.Command = ""
	} else {
		result.commandSet = true
		if len(commands) > 0 {
			result.opts.Command = commands[0]
		}
	}
	if result.commandConflict {
		result.commandSet = true
	}

	if permitOpenSet {
		result.opts.PermitOpen = permitOpen
	} else {
		result.opts.PermitOpen = nil
	}
	if permitListenSet {
		result.opts.PermitListen = permitListen
	} else {
		result.opts.PermitListen = nil
	}
	result.opts.From = result.source.display()

	if len(group) > 1 {
		for _, current := range group[1:] {
			if result.entry.Comment == "" && current.entry.Comment != "" {
				result.entry.Comment = current.entry.Comment
			}
		}
		result.entry.Options = encodeEffectiveOptions(result.source, result.opts, result.commandSet)
	}

	return result, nil
}

func encodeEffectiveOptions(source sourceRule, opts Options, commandSet bool) []string {
	out := make([]string, 0, 8)
	if opts.Restrict {
		out = append(out, "restrict")
	}
	if len(source.tokens) > 0 {
		parts := make([]string, 0, len(source.tokens))
		for _, token := range source.tokens {
			parts = append(parts, token.raw)
		}
		out = append(out, `from="`+escapeOptionValue(strings.Join(parts, ","))+`"`)
	} else if !source.any {
		out = append(out, `from=""`)
	}
	if commandSet {
		out = append(out, `command="`+escapeOptionValue(opts.Command)+`"`)
	}
	if !opts.Restrict {
		if opts.NoPTY {
			out = append(out, "no-pty")
		}
		if opts.NoAgentForwarding {
			out = append(out, "no-agent-forwarding")
		}
		if opts.NoX11Forwarding {
			out = append(out, "no-x11-forwarding")
		}
		if opts.NoPortForwarding {
			out = append(out, "no-port-forwarding")
		}
	}
	for _, permit := range opts.PermitOpen {
		out = append(out, `permitopen="`+escapeOptionValue(permit)+`"`)
	}
	for _, permit := range opts.PermitListen {
		out = append(out, `permitlisten="`+escapeOptionValue(permit)+`"`)
	}
	return out
}

func parseEntryOptions(options []string) (parsedEntry, error) {
	parsed := parsedEntry{source: sourceRule{any: true}}
	for _, raw := range options {
		option := strings.TrimSpace(raw)
		if option == "" {
			return parsedEntry{}, ErrMalformedEntry
		}
		name, rawValue, hasValue := splitOption(option)
		switch name {
		case "no-pty":
			if hasValue {
				return parsedEntry{}, ErrMalformedEntry
			}
			parsed.opts.NoPTY = true
		case "no-agent-forwarding":
			if hasValue {
				return parsedEntry{}, ErrMalformedEntry
			}
			parsed.opts.NoAgentForwarding = true
		case "no-x11-forwarding":
			if hasValue {
				return parsedEntry{}, ErrMalformedEntry
			}
			parsed.opts.NoX11Forwarding = true
		case "no-port-forwarding":
			if hasValue {
				return parsedEntry{}, ErrMalformedEntry
			}
			parsed.opts.NoPortForwarding = true
		case "restrict":
			if hasValue {
				return parsedEntry{}, ErrMalformedEntry
			}
			parsed.opts.Restrict = true
			parsed.opts.NoPTY = true
			parsed.opts.NoAgentForwarding = true
			parsed.opts.NoX11Forwarding = true
			parsed.opts.NoPortForwarding = true
		case "from":
			if !hasValue {
				return parsedEntry{}, ErrMalformedEntry
			}
			value, err := unquoteOptionValue(rawValue)
			if err != nil {
				return parsedEntry{}, ErrMalformedEntry
			}
			tokens, err := parseFromValue(value)
			if err != nil {
				return parsedEntry{}, err
			}
			if !parsed.fromSet {
				parsed.source = sourceRule{}
				parsed.fromSet = true
			}
			for _, token := range tokens {
				parsed.source.tokens = appendUniqueSourceToken(parsed.source.tokens, token)
				if token.wildcard {
					parsed.source.any = true
				}
			}
		case "command":
			if !hasValue {
				return parsedEntry{}, ErrMalformedEntry
			}
			value, err := unquoteOptionValue(rawValue)
			if err != nil {
				return parsedEntry{}, ErrMalformedEntry
			}
			parsed.commandSet = true
			parsed.commandValues = append(parsed.commandValues, value)
			if len(parsed.commandValues) == 1 {
				parsed.opts.Command = value
			} else if value != parsed.opts.Command {
				parsed.commandConflict = true
			}
		case "permitopen":
			if !hasValue {
				return parsedEntry{}, ErrMalformedEntry
			}
			value, err := unquoteOptionValue(rawValue)
			if err != nil || value == "" {
				return parsedEntry{}, ErrMalformedEntry
			}
			parsed.permitOpenSet = true
			parsed.opts.PermitOpen = append(parsed.opts.PermitOpen, value)
		case "permitlisten":
			if !hasValue {
				return parsedEntry{}, ErrMalformedEntry
			}
			value, err := unquoteOptionValue(rawValue)
			if err != nil || value == "" {
				return parsedEntry{}, ErrMalformedEntry
			}
			parsed.permitListenSet = true
			parsed.opts.PermitListen = append(parsed.opts.PermitListen, value)
		default:
			return parsedEntry{}, ErrUnknownOption
		}
	}
	return parsed, nil
}

func splitOption(option string) (name, value string, hasValue bool) {
	index := strings.IndexByte(option, '=')
	if index < 0 {
		return strings.TrimSpace(option), "", false
	}
	return strings.TrimSpace(option[:index]), option[index+1:], true
}

func unquoteOptionValue(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if value[0] != '"' {
		if strings.ContainsRune(value, '"') {
			return "", ErrMalformedEntry
		}
		return value, nil
	}
	if len(value) < 2 || value[len(value)-1] != '"' {
		return "", ErrMalformedEntry
	}

	var builder strings.Builder
	for i := 1; i < len(value)-1; i++ {
		c := value[i]
		if c == '\\' {
			if i+1 >= len(value)-1 {
				return "", ErrMalformedEntry
			}
			i++
			builder.WriteByte(value[i])
			continue
		}
		if c == '"' {
			return "", ErrMalformedEntry
		}
		builder.WriteByte(c)
	}
	return builder.String(), nil
}

func parseFromValue(value string) ([]sourceToken, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}

	parts := strings.Split(value, ",")
	tokens := make([]sourceToken, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, ErrMalformedEntry
		}
		if part == "*" {
			tokens = append(tokens, sourceToken{raw: part, wildcard: true})
			continue
		}
		prefix, err := parseSourcePrefix(part)
		if err != nil {
			return nil, ErrMalformedEntry
		}
		tokens = append(tokens, sourceToken{raw: part, prefix: prefix})
	}
	return tokens, nil
}

func parseSourcePrefix(value string) (netip.Prefix, error) {
	if strings.ContainsRune(value, '/') {
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return netip.Prefix{}, err
		}
		return normalizePrefix(prefix), nil
	}
	addr, err := netip.ParseAddr(value)
	if err != nil {
		return netip.Prefix{}, err
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()).Masked(), nil
}

func normalizePrefix(prefix netip.Prefix) netip.Prefix {
	addr := prefix.Addr()
	if addr.Is4In6() && prefix.Bits() >= 96 {
		return netip.PrefixFrom(addr.Unmap(), prefix.Bits()-96).Masked()
	}
	return prefix.Masked()
}

func checkSourceRule(rule sourceRule, sourceAddr string) error {
	addr, err := parseSourceAddr(sourceAddr)
	if err != nil {
		return ErrSourceDenied
	}
	if rule.any {
		return nil
	}
	for _, token := range rule.tokens {
		if token.wildcard || token.prefix.Contains(addr) {
			return nil
		}
	}
	return ErrSourceDenied
}

func parseSourceAddr(value string) (netip.Addr, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return netip.Addr{}, ErrSourceDenied
	}
	if addr, err := netip.ParseAddr(value); err == nil {
		return addr.Unmap(), nil
	}
	host, _, err := net.SplitHostPort(value)
	if err != nil {
		return netip.Addr{}, err
	}
	host = strings.Trim(host, "[]")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, err
	}
	return addr.Unmap(), nil
}

func intersectSourceRules(a, b sourceRule) sourceRule {
	if a.any && b.any {
		result := sourceRule{any: true}
		if len(a.tokens) > 0 {
			result.tokens = cloneSourceTokens(a.tokens)
		} else {
			result.tokens = cloneSourceTokens(b.tokens)
		}
		return result
	}
	if a.any {
		return cloneSourceRule(b)
	}
	if b.any {
		return cloneSourceRule(a)
	}

	result := sourceRule{}
	seen := make(map[string]struct{})
	for _, left := range a.tokens {
		for _, right := range b.tokens {
			token, ok := intersectSourceToken(left, right)
			if !ok {
				continue
			}
			key := token.prefix.String()
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			result.tokens = append(result.tokens, token)
		}
	}
	return result
}

func intersectSourceToken(a, b sourceToken) (sourceToken, bool) {
	if a.wildcard || b.wildcard {
		if a.wildcard {
			return b, !b.wildcard
		}
		return a, true
	}
	if a.prefix == b.prefix {
		return a, true
	}
	if a.prefix.Bits() <= b.prefix.Bits() && a.prefix.Contains(b.prefix.Addr()) {
		return b, true
	}
	if b.prefix.Bits() <= a.prefix.Bits() && b.prefix.Contains(a.prefix.Addr()) {
		return a, true
	}
	return sourceToken{}, false
}

func (rule sourceRule) display() []string {
	if len(rule.tokens) == 0 {
		return nil
	}
	out := make([]string, 0, len(rule.tokens))
	for _, token := range rule.tokens {
		out = append(out, token.raw)
	}
	return out
}

func intersectStrings(a, b []string) []string {
	seen := make(map[string]struct{}, len(a))
	for _, value := range a {
		seen[value] = struct{}{}
	}
	out := make([]string, 0)
	used := make(map[string]struct{})
	for _, value := range b {
		if _, ok := seen[value]; !ok {
			continue
		}
		if _, ok := used[value]; ok {
			continue
		}
		used[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func splitQuotedFields(line string) ([]string, error) {
	var fields []string
	var builder strings.Builder
	inQuote := false
	escaped := false
	started := false
	flush := func() {
		if started {
			fields = append(fields, builder.String())
			builder.Reset()
			started = false
		}
	}

	for i := 0; i < len(line); i++ {
		c := line[i]
		if inQuote {
			builder.WriteByte(c)
			started = true
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inQuote = false
			}
			continue
		}
		if c == '"' {
			inQuote = true
			builder.WriteByte(c)
			started = true
			continue
		}
		if isASCIISpace(c) {
			flush()
			continue
		}
		builder.WriteByte(c)
		started = true
	}
	if inQuote {
		return nil, ErrMalformedEntry
	}
	flush()
	return fields, nil
}

func splitOptionSegments(field string) ([]string, error) {
	var segments []string
	var builder strings.Builder
	inQuote := false
	escaped := false
	flush := func() error {
		segment := strings.TrimSpace(builder.String())
		builder.Reset()
		if segment == "" {
			return ErrMalformedEntry
		}
		segments = append(segments, segment)
		return nil
	}

	for i := 0; i < len(field); i++ {
		c := field[i]
		if inQuote {
			builder.WriteByte(c)
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inQuote = false
			}
			continue
		}
		if c == '"' {
			inQuote = true
			builder.WriteByte(c)
			continue
		}
		if c == ',' {
			if err := flush(); err != nil {
				return nil, err
			}
			continue
		}
		builder.WriteByte(c)
	}
	if inQuote {
		return nil, ErrMalformedEntry
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return segments, nil
}

func isKeyTypeToken(value string) bool {
	if hasKnownKeyTypePrefix(value) {
		return true
	}
	return strings.ContainsRune(value, '-') && !strings.ContainsAny(value, "=,")
}

func hasKnownKeyTypePrefix(value string) bool {
	lower := strings.ToLower(value)
	for _, prefix := range []string{
		"ssh-",
		"ecdsa-",
		"sk-ssh-",
		"sk-ecdsa-",
		"rsa-sha2-",
		"x509v3-",
		"webauthn-sk-",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func looksLikeOptionField(fields []string) bool {
	if len(fields) == 0 {
		return false
	}
	first := fields[0]
	if strings.ContainsAny(first, "=,") || isKnownBareOption(first) {
		return true
	}
	return len(fields) > 1 && !hasKnownKeyTypePrefix(first) && hasKnownKeyTypePrefix(fields[1])
}

func isKnownBareOption(value string) bool {
	switch value {
	case "no-pty", "no-agent-forwarding", "no-x11-forwarding", "no-port-forwarding", "restrict":
		return true
	default:
		return false
	}
}

func isASCIISpace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	default:
		return false
	}
}

func appendUniqueSourceToken(tokens []sourceToken, token sourceToken) []sourceToken {
	for _, current := range tokens {
		if current.raw == token.raw && current.wildcard == token.wildcard && current.prefix == token.prefix {
			return tokens
		}
	}
	return append(tokens, token)
}

func fingerprintMaterial(material string) string {
	sum := sha256.Sum256([]byte(material))
	return hex.EncodeToString(sum[:])
}

func escapeOptionValue(value string) string {
	var builder strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' || value[i] == '"' {
			builder.WriteByte('\\')
		}
		builder.WriteByte(value[i])
	}
	return builder.String()
}

func denied(err error) Decision {
	if err == nil {
		return Decision{Allowed: false}
	}
	return Decision{Allowed: false, Reason: err.Error()}
}

func (state policyState) entriesCopy() []KeyEntry {
	entries := make([]KeyEntry, 0, len(state.order))
	for _, fingerprint := range state.order {
		key, ok := state.keys[fingerprint]
		if !ok {
			continue
		}
		entries = append(entries, cloneEntry(key.entry))
	}
	return entries
}

func cloneEntry(entry KeyEntry) KeyEntry {
	entry.Options = cloneStrings(entry.Options)
	return entry
}

func cloneOptions(opts Options) Options {
	opts.From = cloneStrings(opts.From)
	opts.PermitOpen = cloneStrings(opts.PermitOpen)
	opts.PermitListen = cloneStrings(opts.PermitListen)
	return opts
}

func cloneSourceRule(rule sourceRule) sourceRule {
	return sourceRule{any: rule.any, tokens: cloneSourceTokens(rule.tokens)}
}

func cloneSourceTokens(tokens []sourceToken) []sourceToken {
	if tokens == nil {
		return nil
	}
	out := make([]sourceToken, len(tokens))
	copy(out, tokens)
	return out
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

const (
	snapshotFormat  = "authorized-keys-policy"
	snapshotVersion = 1
)

type snapshotEnvelope struct {
	Format   string `json:"format"`
	Version  int    `json:"version"`
	Payload  []byte `json:"payload"`
	Checksum string `json:"checksum"`
}

type snapshotPayload struct {
	Version int            `json:"version"`
	Config  PolicyConfig   `json:"config"`
	Entries []KeyEntry     `json:"entries"`
	Order   []string       `json:"order"`
	Index   map[string]int `json:"index"`
	Keys    []snapshotKey  `json:"keys"`
}

type snapshotKey struct {
	Options         Options          `json:"options"`
	SourceAny       bool             `json:"source_any"`
	Sources         []snapshotSource `json:"sources"`
	CommandSet      bool             `json:"command_set"`
	CommandConflict bool             `json:"command_conflict"`
}

type snapshotSource struct {
	Raw      string `json:"raw"`
	Prefix   string `json:"prefix"`
	Wildcard bool   `json:"wildcard"`
}

func badSnapshot(err error) error {
	if err == nil {
		return ErrBadSnapshot
	}
	return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
}
