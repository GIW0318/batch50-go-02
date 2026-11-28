package task

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidKey        = errors.New("invalid verification key")
	ErrKeyConflict       = errors.New("key id already registered with another algorithm")
	ErrKeyLimit          = errors.New("issuer key limit reached")
	ErrMalformedToken    = errors.New("malformed token")
	ErrTypeMismatch      = errors.New("token type or content type mismatch")
	ErrUnknownKey        = errors.New("unknown key id")
	ErrAlgorithmFamily   = errors.New("symmetric and asymmetric algorithm families must not mix")
	ErrAlgorithmMismatch = errors.New("key algorithm does not match token header")
	ErrUseMismatch       = errors.New("key use is not signature")
	ErrSignatureInvalid  = errors.New("signature verification failed")
	ErrTokenExpired      = errors.New("token expired")
	ErrTokenNotYetValid  = errors.New("token not yet valid")
	ErrCriticalHeader    = errors.New("unsupported critical header")
	ErrAudienceMismatch  = errors.New("audience mismatch")
	ErrBudgetExhausted   = errors.New("verification budget exhausted")
	ErrBadSnapshot       = errors.New("invalid verification gate snapshot")
)

const (
	UseSignature  = "sig"
	UseEncryption = "enc"

	snapshotVersion = 1
	cacheHashSize   = sha256.Size
)

// GateConfig carries the key set and budget limits of the gate.
type GateConfig struct {
	MaxKeysPerIssuer   int
	RotationGrace      time.Duration
	RotationGraceQuota int
	AllowedCritical    []string
	VerifyBudget       int
	CacheTTL           time.Duration
}

// Key is one verification key owned by an issuer.
type Key struct {
	ID        string
	Algorithm string
	Use       string
	Material  string
}

// Claims is the verified payload of a token.
type Claims struct {
	Issuer    string
	Subject   string
	Audience  []string
	KeyID     string
	Algorithm string
	ExpiresAt time.Time
	Critical  []string
}

// KeyStat is the read model of one issuer.
type KeyStat struct {
	Issuer   string
	Keys     int
	Retired  int
	Verified int
	Rejected int
}

type retiredKey struct {
	key       Key
	expiresAt time.Time
}

type cacheEntry struct {
	claims    Claims
	expiresAt time.Time
	restored  bool
}

type failureEntry struct {
	err       error
	expiresAt time.Time
}

type failureKey struct {
	digest           [cacheHashSize]byte
	audience         string
	audienceSpecific bool
}

type issuerState struct {
	active     map[string]Key
	retired    []retiredKey
	stats      KeyStat
	budgetUsed int
	graceUsed  int
	cache      map[[cacheHashSize]byte]*cacheEntry
	failures   map[failureKey]failureEntry
}

// JwtVerifyGate verifies tokens for one or more issuers.
type JwtVerifyGate struct {
	cfg             GateConfig
	allowedCritical map[string]struct{}
	mu              sync.Mutex
	now             time.Time
	nowSet          bool
	issuers         map[string]*issuerState
}

func NewJwtVerifyGate(cfg GateConfig) *JwtVerifyGate {
	cfg.AllowedCritical = append([]string(nil), cfg.AllowedCritical...)
	allowed := make(map[string]struct{}, len(cfg.AllowedCritical))
	for _, name := range cfg.AllowedCritical {
		allowed[name] = struct{}{}
	}
	return &JwtVerifyGate{
		cfg:             cfg,
		allowedCritical: allowed,
		now:             time.Now(),
		nowSet:          true,
		issuers:         make(map[string]*issuerState),
	}
}

func (g *JwtVerifyGate) SetNow(now time.Time) {
	g.mu.Lock()
	g.now = now
	g.nowSet = true
	for _, st := range g.issuers {
		st.failures = make(map[failureKey]failureEntry)
	}
	g.mu.Unlock()
}

func (g *JwtVerifyGate) AddKey(issuer string, k Key) error {
	if strings.TrimSpace(issuer) == "" || !validKey(k) {
		return ErrInvalidKey
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	st := g.issuerLocked(issuer)
	if existing, ok := st.active[k.ID]; ok && existing.Algorithm != k.Algorithm {
		return ErrKeyConflict
	}
	if existing, ok := st.active[k.ID]; ok && keysEqual(existing, k) {
		return nil
	}
	if _, exists := st.active[k.ID]; !exists && len(st.active) >= maxInt(g.cfg.MaxKeysPerIssuer, 0) {
		return ErrKeyLimit
	}

	st.active[k.ID] = copyKey(k)
	st.removeRetiredExactLocked(k)
	st.invalidateKey(k.ID)
	st.failures = make(map[failureKey]failureEntry)
	return nil
}

func (g *JwtVerifyGate) RemoveKey(issuer, kid string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	st := g.issuers[issuer]
	if st == nil {
		return ErrUnknownKey
	}

	found := false
	if _, ok := st.active[kid]; ok {
		delete(st.active, kid)
		found = true
	}
	kept := st.retired[:0]
	for _, entry := range st.retired {
		if entry.key.ID == kid {
			found = true
			continue
		}
		kept = append(kept, entry)
	}
	st.retired = kept
	if !found {
		return ErrUnknownKey
	}
	st.invalidateKey(kid)
	st.failures = make(map[failureKey]failureEntry)
	return nil
}

func (g *JwtVerifyGate) Rotate(issuer string, keys []Key) int {
	if strings.TrimSpace(issuer) == "" {
		return 0
	}

	next, ok := normalizeKeys(keys, maxInt(g.cfg.MaxKeysPerIssuer, 0))
	if !ok {
		return 0
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.currentNowLocked()
	st := g.issuerLocked(issuer)
	st.pruneRetiredLocked(now)

	activeChanged := len(next) != len(st.active)
	if !activeChanged {
		for id, key := range st.active {
			replacement, present := next[id]
			if !present || !keysEqual(key, replacement) {
				activeChanged = true
				break
			}
		}
	}

	grace := g.cfg.RotationGrace
	for _, old := range st.active {
		replacement, remainsActive := next[old.ID]
		if remainsActive && keysEqual(old, replacement) {
			continue
		}
		if grace > 0 {
			st.addRetiredLocked(old, now.Add(grace))
		}
	}

	st.active = next
	for _, key := range st.active {
		st.removeRetiredExactLocked(key)
	}
	st.pruneRetiredLocked(now)
	if activeChanged {
		st.cache = make(map[[cacheHashSize]byte]*cacheEntry)
		st.failures = make(map[failureKey]failureEntry)
	}

	return len(st.active) + len(st.retired)
}

func (g *JwtVerifyGate) Verify(token string) (Claims, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.verifyLocked(token, "", false)
}

func (g *JwtVerifyGate) VerifyAudience(token, audience string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, err := g.verifyLocked(token, audience, true)
	return err
}

func (g *JwtVerifyGate) Stats(issuer string) KeyStat {
	g.mu.Lock()
	defer g.mu.Unlock()

	st := g.issuers[issuer]
	if st == nil {
		return KeyStat{Issuer: issuer}
	}
	now := g.currentNowLocked()
	st.pruneRetiredLocked(now)
	st.pruneCacheLocked(now)
	st.pruneFailuresLocked(now)
	return KeyStat{
		Issuer:   issuer,
		Keys:     len(st.active),
		Retired:  len(st.retired),
		Verified: st.stats.Verified,
		Rejected: st.stats.Rejected,
	}
}

func (g *JwtVerifyGate) KeyCount(issuer string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if st := g.issuers[issuer]; st != nil {
		return len(st.active)
	}
	return 0
}

func (g *JwtVerifyGate) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.currentNowLocked()
	issuers := make([]string, 0, len(g.issuers))
	for issuer := range g.issuers {
		issuers = append(issuers, issuer)
	}
	sort.Strings(issuers)

	snap := gateSnapshot{Version: snapshotVersion}
	for _, issuer := range issuers {
		st := g.issuers[issuer]
		st.pruneRetiredLocked(now)
		st.pruneCacheLocked(now)
		st.pruneFailuresLocked(now)

		item := issuerSnapshot{
			Issuer:     issuer,
			BudgetUsed: st.budgetUsed,
			GraceUsed:  st.graceUsed,
			Stats: KeyStat{
				Issuer:   issuer,
				Keys:     len(st.active),
				Retired:  len(st.retired),
				Verified: st.stats.Verified,
				Rejected: st.stats.Rejected,
			},
		}

		activeIDs := make([]string, 0, len(st.active))
		for id := range st.active {
			activeIDs = append(activeIDs, id)
		}
		sort.Strings(activeIDs)
		for _, id := range activeIDs {
			item.Active = append(item.Active, snapshotKeyFromKey(st.active[id]))
		}

		for _, retired := range st.retired {
			item.Retired = append(item.Retired, snapshotRetired{
				Key:       snapshotKeyFromKey(retired.key),
				ExpiresAt: retired.expiresAt,
			})
		}
		sort.Slice(item.Retired, func(i, j int) bool {
			a, b := item.Retired[i], item.Retired[j]
			if a.Key.ID != b.Key.ID {
				return a.Key.ID < b.Key.ID
			}
			if a.Key.Algorithm != b.Key.Algorithm {
				return a.Key.Algorithm < b.Key.Algorithm
			}
			if a.Key.MaterialB64 != b.Key.MaterialB64 {
				return a.Key.MaterialB64 < b.Key.MaterialB64
			}
			return a.ExpiresAt.Before(b.ExpiresAt)
		})

		hashes := make([]string, 0, len(st.cache))
		for digest := range st.cache {
			hashes = append(hashes, hex.EncodeToString(digest[:]))
		}
		sort.Strings(hashes)
		for _, hash := range hashes {
			raw, _ := hex.DecodeString(hash)
			var digest [cacheHashSize]byte
			copy(digest[:], raw)
			entry := st.cache[digest]
			item.Cache = append(item.Cache, snapshotCache{
				Digest:    hash,
				Claims:    copyClaims(entry.claims),
				ExpiresAt: entry.expiresAt,
				Restored:  entry.restored,
			})
		}

		snap.Issuers = append(snap.Issuers, item)
	}

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (g *JwtVerifyGate) Restore(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("%w: empty snapshot", ErrBadSnapshot)
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	var snap gateSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snap.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrBadSnapshot, snap.Version)
	}

	restored := make(map[string]*issuerState, len(snap.Issuers))
	for _, item := range snap.Issuers {
		if strings.TrimSpace(item.Issuer) == "" {
			return fmt.Errorf("%w: blank issuer", ErrBadSnapshot)
		}
		if _, exists := restored[item.Issuer]; exists {
			return fmt.Errorf("%w: duplicate issuer %q", ErrBadSnapshot, item.Issuer)
		}
		active, err := restoreActiveKeys(item.Active, maxInt(g.cfg.MaxKeysPerIssuer, 0))
		if err != nil {
			return err
		}
		retired, err := restoreRetiredKeys(item.Retired)
		if err != nil {
			return err
		}
		if item.BudgetUsed < 0 || item.BudgetUsed > maxInt(g.cfg.VerifyBudget, 0) {
			return fmt.Errorf("%w: invalid budget counter", ErrBadSnapshot)
		}
		if item.GraceUsed < 0 || item.GraceUsed > maxInt(g.cfg.RotationGraceQuota, 0) {
			return fmt.Errorf("%w: invalid grace counter", ErrBadSnapshot)
		}
		if item.Stats.Verified < 0 || item.Stats.Rejected < 0 {
			return fmt.Errorf("%w: invalid statistics", ErrBadSnapshot)
		}
		cache, err := restoreCache(item.Cache, item.Issuer)
		if err != nil {
			return err
		}
		if len(cache) > item.BudgetUsed {
			return fmt.Errorf("%w: cache exceeds verification budget", ErrBadSnapshot)
		}

		st := &issuerState{
			active:     active,
			retired:    retired,
			stats:      KeyStat{Issuer: item.Issuer, Verified: item.Stats.Verified, Rejected: item.Stats.Rejected},
			budgetUsed: item.BudgetUsed,
			graceUsed:  item.GraceUsed,
			cache:      cache,
			failures:   make(map[failureKey]failureEntry),
		}
		restored[item.Issuer] = st
	}

	g.issuers = restored
	return nil
}

func (g *JwtVerifyGate) verifyLocked(token, audience string, checkAudience bool) (Claims, error) {
	parsed, err := parseJWT(token)
	if err != nil {
		g.rejectUnparsedIssuerLocked(token)
		return Claims{}, err
	}

	st := g.issuers[parsed.claims.Issuer]
	if st == nil {
		return Claims{}, ErrUnknownKey
	}

	now := g.currentNowLocked()
	st.pruneRetiredLocked(now)

	if entry, ok := st.cache[parsed.digest]; ok {
		if !now.Before(entry.expiresAt) {
			delete(st.cache, parsed.digest)
		} else if err := validateTimes(parsed, now); err != nil {
			delete(st.cache, parsed.digest)
			return g.rejectCachedLocked(st, parsed, now, err)
		} else if err := validateCritical(parsed.critical, g.allowedCritical); err != nil {
			return g.rejectCachedLocked(st, parsed, now, err)
		} else if checkAudience && !containsString(parsed.claims.Audience, audience) {
			return g.rejectAudienceLocked(st)
		} else {
			if entry.restored {
				entry.restored = false
			} else {
				st.stats.Verified++
			}
			return copyClaims(entry.claims), nil
		}
	}
	if failure, ok := st.failures[failureKey{digest: parsed.digest}]; ok {
		if !now.Before(failure.expiresAt) {
			delete(st.failures, failureKey{digest: parsed.digest})
		} else {
			st.stats.Rejected++
			return Claims{}, failure.err
		}
	}
	if checkAudience {
		key := failureKey{digest: parsed.digest, audience: audience, audienceSpecific: true}
		if failure, ok := st.failures[key]; ok {
			if !now.Before(failure.expiresAt) {
				delete(st.failures, key)
			} else {
				st.stats.Rejected++
				return Claims{}, failure.err
			}
		}
	}

	active, retired, err := selectCandidates(st, parsed.algorithm, parsed.keyID)
	if err != nil {
		return g.rejectLocked(st, err)
	}

	activeSig := signatureCandidates(active)
	retiredSig := signatureCandidatesRetired(retired)
	if len(activeSig) == 0 && len(retiredSig) == 0 {
		return g.rejectLocked(st, ErrUseMismatch)
	}
	if len(activeSig) == 0 && st.graceUsed >= maxInt(g.cfg.RotationGraceQuota, 0) {
		return g.rejectLocked(st, ErrUnknownKey)
	}

	if st.budgetUsed >= maxInt(g.cfg.VerifyBudget, 0) {
		return g.rejectLocked(st, ErrBudgetExhausted)
	}
	st.budgetUsed++

	var matched *retiredKey
	signatureOK := false
	for i := range activeSig {
		if signatureMatches(parsed, activeSig[i]) {
			signatureOK = true
			break
		}
	}
	if !signatureOK {
		for i := range retiredSig {
			if signatureMatches(parsed, retiredSig[i].key) {
				signatureOK = true
				matched = &retiredSig[i]
				break
			}
		}
	}
	if !signatureOK {
		return g.rejectCachedLocked(st, parsed, now, ErrSignatureInvalid)
	}
	if err := validateCritical(parsed.critical, g.allowedCritical); err != nil {
		return g.rejectCachedLocked(st, parsed, now, err)
	}
	if err := validateTimes(parsed, now); err != nil {
		return g.rejectCachedLocked(st, parsed, now, err)
	}
	if checkAudience && !containsString(parsed.claims.Audience, audience) {
		return g.rejectAudienceCachedLocked(st, parsed, now, audience)
	}
	if matched != nil && st.graceUsed >= maxInt(g.cfg.RotationGraceQuota, 0) {
		return g.rejectCachedLocked(st, parsed, now, ErrUnknownKey)
	}

	st.stats.Verified++
	delete(st.failures, failureKey{digest: parsed.digest})
	if checkAudience {
		delete(st.failures, failureKey{digest: parsed.digest, audience: audience, audienceSpecific: true})
	}
	if matched != nil {
		st.graceUsed++
	}

	if g.cfg.CacheTTL > 0 {
		cacheUntil := now.Add(g.cfg.CacheTTL)
		if matched != nil && matched.expiresAt.Before(cacheUntil) {
			cacheUntil = matched.expiresAt
		}
		if cacheUntil.After(now) {
			st.cache[parsed.digest] = &cacheEntry{
				claims:    copyClaims(parsed.claims),
				expiresAt: cacheUntil,
			}
		}
	}

	return copyClaims(parsed.claims), nil
}

func (g *JwtVerifyGate) rejectCachedLocked(st *issuerState, parsed *parsedJWT, now time.Time, err error) (Claims, error) {
	st.stats.Rejected++
	if g.cfg.CacheTTL > 0 {
		st.failures[failureKey{digest: parsed.digest}] = failureEntry{err: err, expiresAt: now.Add(g.cfg.CacheTTL)}
	}
	return Claims{}, err
}

func (g *JwtVerifyGate) rejectLocked(st *issuerState, err error) (Claims, error) {
	st.stats.Rejected++
	return Claims{}, err
}

func (g *JwtVerifyGate) rejectAudienceLocked(st *issuerState) (Claims, error) {
	st.stats.Rejected++
	return Claims{}, ErrAudienceMismatch
}

func (g *JwtVerifyGate) rejectAudienceCachedLocked(st *issuerState, parsed *parsedJWT, now time.Time, audience string) (Claims, error) {
	st.stats.Rejected++
	if g.cfg.CacheTTL > 0 {
		key := failureKey{digest: parsed.digest, audience: audience, audienceSpecific: true}
		st.failures[key] = failureEntry{err: ErrAudienceMismatch, expiresAt: now.Add(g.cfg.CacheTTL)}
	}
	return Claims{}, ErrAudienceMismatch
}

func (g *JwtVerifyGate) rejectUnparsedIssuerLocked(token string) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return
	}
	claimsJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return
	}
	claims, err := decodeJSONObject(claimsJSON)
	if err != nil {
		return
	}
	issuer, present, err := objectString(claims, "iss", true)
	if err != nil || !present {
		return
	}
	if st := g.issuers[issuer]; st != nil {
		st.stats.Rejected++
	}
}

func (g *JwtVerifyGate) currentNowLocked() time.Time {
	if g.nowSet {
		return g.now
	}
	return time.Now()
}

func (g *JwtVerifyGate) issuerLocked(issuer string) *issuerState {
	if g.issuers == nil {
		g.issuers = make(map[string]*issuerState)
	}
	st := g.issuers[issuer]
	if st == nil {
		st = &issuerState{
			active:   make(map[string]Key),
			stats:    KeyStat{Issuer: issuer},
			cache:    make(map[[cacheHashSize]byte]*cacheEntry),
			failures: make(map[failureKey]failureEntry),
		}
		g.issuers[issuer] = st
	}
	return st
}

func (s *issuerState) invalidateKey(kid string) {
	for digest, entry := range s.cache {
		if entry.claims.KeyID == kid {
			delete(s.cache, digest)
		}
	}
}

func (s *issuerState) pruneRetiredLocked(now time.Time) {
	kept := s.retired[:0]
	for _, entry := range s.retired {
		if now.Before(entry.expiresAt) {
			kept = append(kept, entry)
		}
	}
	s.retired = kept
}

func (s *issuerState) pruneCacheLocked(now time.Time) {
	for digest, entry := range s.cache {
		if !now.Before(entry.expiresAt) {
			delete(s.cache, digest)
		}
	}
}

func (s *issuerState) pruneFailuresLocked(now time.Time) {
	for digest, entry := range s.failures {
		if !now.Before(entry.expiresAt) {
			delete(s.failures, digest)
		}
	}
}

func (s *issuerState) addRetiredLocked(key Key, expiresAt time.Time) {
	for i := range s.retired {
		if keysEqual(s.retired[i].key, key) {
			if expiresAt.After(s.retired[i].expiresAt) {
				s.retired[i].expiresAt = expiresAt
			}
			return
		}
	}
	s.retired = append(s.retired, retiredKey{key: copyKey(key), expiresAt: expiresAt})
}

func (s *issuerState) removeRetiredExactLocked(key Key) {
	kept := s.retired[:0]
	for _, entry := range s.retired {
		if !keysEqual(entry.key, key) {
			kept = append(kept, entry)
		}
	}
	s.retired = kept
}

type parsedJWT struct {
	claims       Claims
	algorithm    string
	keyID        string
	critical     []string
	notBefore    *time.Time
	expPresent   bool
	signingInput string
	signature    []byte
	digest       [cacheHashSize]byte
}

func parseJWT(token string) (*parsedJWT, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrMalformedToken
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrMalformedToken
	}
	claimsJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrMalformedToken
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrMalformedToken
	}

	header, err := decodeJSONObject(headerJSON)
	if err != nil {
		return nil, err
	}
	claimsObject, err := decodeJSONObject(claimsJSON)
	if err != nil {
		return nil, err
	}

	algorithm, ok, err := objectString(header, "alg", true)
	if err != nil || !ok || algorithm == "" {
		return nil, ErrMalformedToken
	}
	keyID, ok, err := objectString(header, "kid", true)
	if err != nil || !ok || keyID == "" {
		return nil, ErrMalformedToken
	}
	typ, ok, err := objectString(header, "typ", true)
	if err != nil || !ok {
		return nil, ErrMalformedToken
	}
	if typ != "JWT" {
		return nil, ErrTypeMismatch
	}
	if cty, present, err := objectString(header, "cty", false); err != nil {
		return nil, err
	} else if present && cty != "" {
		return nil, ErrTypeMismatch
	}
	critical, err := objectCritical(header)
	if err != nil {
		return nil, err
	}
	if _, ok := tokenAlgorithmFamily(algorithm); !ok {
		return nil, ErrMalformedToken
	}

	issuer, ok, err := objectString(claimsObject, "iss", true)
	if err != nil || !ok {
		return nil, ErrMalformedToken
	}
	subject, ok, err := objectString(claimsObject, "sub", true)
	if err != nil || !ok {
		return nil, ErrMalformedToken
	}
	audience, err := objectAudience(claimsObject)
	if err != nil {
		return nil, err
	}
	expiresAt, expPresent, err := objectNumericDate(claimsObject, "exp")
	if err != nil {
		return nil, err
	}
	notBefore, nbfPresent, err := objectNumericDate(claimsObject, "nbf")
	if err != nil {
		return nil, err
	}
	if !nbfPresent {
		notBefore = time.Time{}
	}

	parsed := &parsedJWT{
		claims: Claims{
			Issuer:    issuer,
			Subject:   subject,
			Audience:  append([]string(nil), audience...),
			KeyID:     keyID,
			Algorithm: algorithm,
			ExpiresAt: expiresAt,
			Critical:  append([]string(nil), critical...),
		},
		algorithm:    algorithm,
		keyID:        keyID,
		critical:     append([]string(nil), critical...),
		expPresent:   expPresent,
		signingInput: parts[0] + "." + parts[1],
		signature:    signature,
		digest:       sha256.Sum256([]byte(token)),
	}
	if nbfPresent {
		nbf := notBefore
		parsed.notBefore = &nbf
	}
	return parsed, nil
}

func decodeJSONObject(data []byte) (map[string]json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		return nil, ErrMalformedToken
	}
	return object, nil
}

func objectString(object map[string]json.RawMessage, name string, required bool) (string, bool, error) {
	raw, present := object[name]
	if !present {
		if required {
			return "", false, ErrMalformedToken
		}
		return "", false, nil
	}
	if isJSONNull(raw) {
		return "", false, ErrMalformedToken
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", false, ErrMalformedToken
	}
	return value, true, nil
}

func objectCritical(header map[string]json.RawMessage) ([]string, error) {
	raw, present := header["crit"]
	if !present {
		return nil, nil
	}
	if isJSONNull(raw) {
		return nil, ErrMalformedToken
	}
	critical, err := decodeStringArray(raw)
	if err != nil {
		return nil, ErrMalformedToken
	}
	return critical, nil
}

func objectAudience(object map[string]json.RawMessage) ([]string, error) {
	raw, present := object["aud"]
	if !present || isJSONNull(raw) {
		return nil, ErrMalformedToken
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, ErrMalformedToken
	}
	if trimmed[0] == '"' {
		var value string
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return nil, ErrMalformedToken
		}
		return []string{value}, nil
	}
	if trimmed[0] == '[' {
		values, err := decodeStringArray(trimmed)
		if err != nil {
			return nil, ErrMalformedToken
		}
		return values, nil
	}
	return nil, ErrMalformedToken
}

func decodeStringArray(raw []byte) ([]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, ErrMalformedToken
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil || items == nil {
		return nil, ErrMalformedToken
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		if isJSONNull(item) {
			return nil, ErrMalformedToken
		}
		var value string
		if err := json.Unmarshal(item, &value); err != nil {
			return nil, ErrMalformedToken
		}
		values = append(values, value)
	}
	return values, nil
}

func objectNumericDate(object map[string]json.RawMessage, name string) (time.Time, bool, error) {
	raw, present := object[name]
	if !present {
		return time.Time{}, false, nil
	}
	if isJSONNull(raw) {
		return time.Time{}, false, ErrMalformedToken
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return time.Time{}, false, ErrMalformedToken
	}
	number, ok := value.(json.Number)
	if !ok {
		return time.Time{}, false, ErrMalformedToken
	}
	seconds, err := strconv.ParseFloat(number.String(), 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return time.Time{}, false, ErrMalformedToken
	}
	whole, fraction := math.Modf(seconds)
	return time.Unix(int64(whole), int64(fraction*float64(time.Second))).UTC(), true, nil
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func selectCandidates(st *issuerState, algorithm, keyID string) ([]Key, []retiredKey, error) {
	family, ok := tokenAlgorithmFamily(algorithm)
	if !ok {
		return nil, nil, ErrMalformedToken
	}

	var active []Key
	var retired []retiredKey
	sawFamily := false
	sawMismatch := false

	consider := func(key Key) (exact bool) {
		keyFamily, valid := algorithmFamily(key.Algorithm)
		if !valid {
			return false
		}
		if keyFamily != family {
			sawFamily = true
			return false
		}
		if key.Algorithm != algorithm {
			sawMismatch = true
			return false
		}
		return true
	}

	if key, present := st.active[keyID]; present && consider(key) {
		active = append(active, copyKey(key))
	}
	for _, entry := range st.retired {
		if entry.key.ID == keyID && consider(entry.key) {
			retired = append(retired, retiredKey{key: copyKey(entry.key), expiresAt: entry.expiresAt})
		}
	}

	if len(active) == 0 && len(retired) == 0 {
		if sawMismatch {
			return nil, nil, ErrAlgorithmMismatch
		}
		if sawFamily {
			return nil, nil, ErrAlgorithmFamily
		}
		return nil, nil, ErrUnknownKey
	}
	return active, retired, nil
}

func signatureCandidates(keys []Key) []Key {
	result := make([]Key, 0, len(keys))
	for _, key := range keys {
		if key.Use == UseSignature {
			result = append(result, key)
		}
	}
	return result
}

func signatureCandidatesRetired(keys []retiredKey) []retiredKey {
	result := make([]retiredKey, 0, len(keys))
	for _, key := range keys {
		if key.key.Use == UseSignature {
			result = append(result, key)
		}
	}
	return result
}

func signatureMatches(parsed *parsedJWT, key Key) bool {
	mac := hmac.New(sha256.New, []byte(key.Material))
	_, _ = mac.Write([]byte(parsed.signingInput))
	return hmac.Equal(mac.Sum(nil), parsed.signature)
}

func validateCritical(critical []string, allowed map[string]struct{}) error {
	for _, name := range critical {
		if _, supported := allowed[name]; !supported {
			return ErrCriticalHeader
		}
	}
	return nil
}

func validateTimes(parsed *parsedJWT, now time.Time) error {
	if !parsed.expPresent || !parsed.claims.ExpiresAt.After(now) {
		return ErrTokenExpired
	}
	if parsed.notBefore != nil && parsed.notBefore.After(now) {
		return ErrTokenNotYetValid
	}
	return nil
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func algorithmFamily(algorithm string) (string, bool) {
	switch algorithm {
	case "HS256", "HS384":
		return "symmetric", true
	case "RS256", "ES256":
		return "asymmetric", true
	default:
		return "", false
	}
}

func tokenAlgorithmFamily(algorithm string) (string, bool) {
	if family, ok := algorithmFamily(algorithm); ok {
		return family, true
	}
	switch {
	case strings.HasPrefix(algorithm, "HS") && len(algorithm) > 2:
		return "symmetric", true
	case (strings.HasPrefix(algorithm, "RS") || strings.HasPrefix(algorithm, "ES")) && len(algorithm) > 2:
		return "asymmetric", true
	default:
		return "", false
	}
}

func validKey(key Key) bool {
	if strings.TrimSpace(key.ID) == "" || strings.TrimSpace(key.Material) == "" {
		return false
	}
	_, ok := algorithmFamily(key.Algorithm)
	return ok
}

func normalizeKeys(keys []Key, limit int) (map[string]Key, bool) {
	normalized := make(map[string]Key, len(keys))
	for _, key := range keys {
		if !validKey(key) {
			return nil, false
		}
		if existing, present := normalized[key.ID]; present && existing.Algorithm != key.Algorithm {
			return nil, false
		}
		normalized[key.ID] = copyKey(key)
	}
	if len(normalized) > limit {
		return nil, false
	}
	return normalized, true
}

func keysEqual(a, b Key) bool {
	return a.ID == b.ID && a.Algorithm == b.Algorithm && a.Use == b.Use && a.Material == b.Material
}

func copyKey(key Key) Key {
	return key
}

func copyClaims(claims Claims) Claims {
	claims.Audience = append([]string(nil), claims.Audience...)
	claims.Critical = append([]string(nil), claims.Critical...)
	return claims
}

func maxInt(value, minimum int) int {
	if value < minimum {
		return minimum
	}
	return value
}

type gateSnapshot struct {
	Version int              `json:"version"`
	Issuers []issuerSnapshot `json:"issuers"`
}

type issuerSnapshot struct {
	Issuer     string            `json:"issuer"`
	Active     []snapshotKey     `json:"active"`
	Retired    []snapshotRetired `json:"retired"`
	BudgetUsed int               `json:"budget_used"`
	GraceUsed  int               `json:"grace_used"`
	Stats      KeyStat           `json:"stats"`
	Cache      []snapshotCache   `json:"cache,omitempty"`
}

type snapshotKey struct {
	ID          string `json:"id"`
	Algorithm   string `json:"algorithm"`
	Use         string `json:"use"`
	MaterialB64 string `json:"material"`
}

type snapshotRetired struct {
	Key       snapshotKey `json:"key"`
	ExpiresAt time.Time   `json:"expires_at"`
}

type snapshotCache struct {
	Digest    string    `json:"digest"`
	Claims    Claims    `json:"claims"`
	ExpiresAt time.Time `json:"expires_at"`
	Restored  bool      `json:"restored,omitempty"`
}

func snapshotKeyFromKey(key Key) snapshotKey {
	return snapshotKey{
		ID:          key.ID,
		Algorithm:   key.Algorithm,
		Use:         key.Use,
		MaterialB64: base64.StdEncoding.EncodeToString([]byte(key.Material)),
	}
}

func (key snapshotKey) toKey() (Key, error) {
	material, err := base64.StdEncoding.DecodeString(key.MaterialB64)
	if err != nil {
		return Key{}, fmt.Errorf("%w: invalid key material", ErrBadSnapshot)
	}
	result := Key{ID: key.ID, Algorithm: key.Algorithm, Use: key.Use, Material: string(material)}
	if !validKey(result) {
		return Key{}, fmt.Errorf("%w: invalid key", ErrBadSnapshot)
	}
	return result, nil
}

func restoreActiveKeys(keys []snapshotKey, limit int) (map[string]Key, error) {
	if len(keys) > limit {
		return nil, fmt.Errorf("%w: issuer exceeds key limit", ErrBadSnapshot)
	}
	active := make(map[string]Key, len(keys))
	for _, encoded := range keys {
		key, err := encoded.toKey()
		if err != nil {
			return nil, err
		}
		if _, duplicate := active[key.ID]; duplicate {
			return nil, fmt.Errorf("%w: duplicate active key", ErrBadSnapshot)
		}
		active[key.ID] = key
	}
	return active, nil
}

func restoreRetiredKeys(keys []snapshotRetired) ([]retiredKey, error) {
	retired := make([]retiredKey, 0, len(keys))
	for _, encoded := range keys {
		key, err := encoded.Key.toKey()
		if err != nil {
			return nil, err
		}
		retired = append(retired, retiredKey{key: key, expiresAt: encoded.ExpiresAt})
	}
	return retired, nil
}

func restoreCache(entries []snapshotCache, issuer string) (map[[cacheHashSize]byte]*cacheEntry, error) {
	cache := make(map[[cacheHashSize]byte]*cacheEntry, len(entries))
	for _, encoded := range entries {
		raw, err := hex.DecodeString(encoded.Digest)
		if err != nil || len(raw) != cacheHashSize {
			return nil, fmt.Errorf("%w: invalid cache digest", ErrBadSnapshot)
		}
		var digest [cacheHashSize]byte
		copy(digest[:], raw)
		if _, duplicate := cache[digest]; duplicate {
			return nil, fmt.Errorf("%w: duplicate cache entry", ErrBadSnapshot)
		}
		if encoded.Claims.Issuer != issuer || strings.TrimSpace(encoded.Claims.KeyID) == "" {
			return nil, fmt.Errorf("%w: invalid cached claims", ErrBadSnapshot)
		}
		if _, valid := algorithmFamily(encoded.Claims.Algorithm); !valid || encoded.Claims.ExpiresAt.IsZero() {
			return nil, fmt.Errorf("%w: invalid cached claims", ErrBadSnapshot)
		}
		cache[digest] = &cacheEntry{
			claims:    copyClaims(encoded.Claims),
			expiresAt: encoded.ExpiresAt,
			restored:  true,
		}
	}
	return cache, nil
}
