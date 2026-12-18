package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	timertabschema "github.com/ginden/timertab/schema"
	"gopkg.in/yaml.v3"
)

var (
	validID           = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	validEnv          = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	validDirective    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
	validMemoryMax    = regexp.MustCompile(`^(?i:infinity|[0-9]+(?:[KMGTPE])?)$`)
	validCPUQuota     = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?%$`)
	compiledSchema    *jsonschema.Schema
	compiledSchemaMu  sync.Once
	compiledSchemaErr error
)

var allowedShorthand = map[string]struct{}{
	"@hourly":   {},
	"@daily":    {},
	"@weekly":   {},
	"@monthly":  {},
	"@yearly":   {},
	"@annually": {},
	"@reboot":   {},
}

type SchemaViolation struct {
	Path    string
	Message string
}

type SchemaValidationError struct {
	Violations []SchemaViolation
}

func (e *SchemaValidationError) Error() string {
	if len(e.Violations) == 0 {
		return "schema validation failed"
	}
	if len(e.Violations) == 1 {
		v := e.Violations[0]
		return fmt.Sprintf("schema validation failed at %s: %s", v.Path, v.Message)
	}

	parts := make([]string, 0, len(e.Violations))
	for _, violation := range e.Violations {
		parts = append(parts, fmt.Sprintf("%s: %s", violation.Path, violation.Message))
	}
	return fmt.Sprintf("schema validation failed: %s", strings.Join(parts, "; "))
}

func validateConfigSchema(raw any) error {
	doc, err := toJSONValue(raw)
	if err != nil {
		return fmt.Errorf("schema validation failed: %w", err)
	}

	schema, err := loadCompiledSchema()
	if err != nil {
		return err
	}

	if err := schema.Validate(doc); err != nil {
		var validationErr *jsonschema.ValidationError
		if errors.As(err, &validationErr) {
			return asSchemaValidationError(validationErr)
		}
		return fmt.Errorf("schema validation failed: %w", err)
	}
	return nil
}

func loadCompiledSchema() (*jsonschema.Schema, error) {
	compiledSchemaMu.Do(func() {
		// Ship validation rules inside the binary so release builds do not depend on
		// the repo layout or a copied schema file being present at runtime.
		var schemaDoc any
		if err := json.Unmarshal(timertabschema.V1JSON, &schemaDoc); err != nil {
			compiledSchemaErr = fmt.Errorf("parse embedded schema/v1.json: %w", err)
			return
		}

		compiler := jsonschema.NewCompiler()
		if err := compiler.AddResource(timertabschema.V1URL, schemaDoc); err != nil {
			compiledSchemaErr = fmt.Errorf("load embedded schema/v1.json: %w", err)
			return
		}

		var err error
		compiledSchema, err = compiler.Compile(timertabschema.V1URL)
		if err != nil {
			compiledSchemaErr = fmt.Errorf("compile embedded schema/v1.json: %w", err)
		}
	})
	if compiledSchemaErr != nil {
		return nil, compiledSchemaErr
	}
	return compiledSchema, nil
}

func toJSONValue(value any) (any, error) {
	switch typed := value.(type) {
	case nil, bool, string,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64:
		return typed, nil
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, child := range typed {
			converted, err := toJSONValue(child)
			if err != nil {
				return nil, err
			}
			out[key] = converted
		}
		return out, nil
	case map[any]any:
		out := make(map[string]any, len(typed))
		for key, child := range typed {
			keyString, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("non-string object key %T", key)
			}
			converted, err := toJSONValue(child)
			if err != nil {
				return nil, err
			}
			out[keyString] = converted
		}
		return out, nil
	case []any:
		out := make([]any, len(typed))
		for idx, item := range typed {
			converted, err := toJSONValue(item)
			if err != nil {
				return nil, err
			}
			out[idx] = converted
		}
		return out, nil
	default:
		// yaml.v3 already gives us JSON-compatible scalars for the remaining cases;
		// keep them as-is instead of forcing another lossy conversion step.
		return typed, nil
	}
}

func asSchemaValidationError(err *jsonschema.ValidationError) error {
	printer := message.NewPrinter(language.English)
	violations := make([]SchemaViolation, 0, 8)
	collectSchemaViolations(err, nil, printer, &violations)

	if len(violations) == 0 {
		violations = append(violations, SchemaViolation{
			Path:    "$",
			Message: err.Error(),
		})
	}

	sort.SliceStable(violations, func(i, j int) bool {
		if violations[i].Path == violations[j].Path {
			return violations[i].Message < violations[j].Message
		}
		return violations[i].Path < violations[j].Path
	})

	unique := make([]SchemaViolation, 0, len(violations))
	seen := make(map[string]struct{}, len(violations))
	for _, violation := range violations {
		key := violation.Path + "\x00" + violation.Message
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, violation)
	}

	return &SchemaValidationError{Violations: unique}
}

func collectSchemaViolations(
	err *jsonschema.ValidationError,
	inheritedPath []string,
	printer *message.Printer,
	violations *[]SchemaViolation,
) {
	currentPath := inheritedPath
	if len(err.InstanceLocation) > 0 {
		currentPath = err.InstanceLocation
	}

	// Walk to leaf causes so users see concrete field-level failures instead of
	// generic aggregate schema errors emitted by parent combinators.
	if len(err.Causes) == 0 {
		message := err.ErrorKind.LocalizedString(printer)
		if message == "" {
			message = err.Error()
		}
		*violations = append(*violations, SchemaViolation{
			Path:    jsonPathFromTokens(currentPath),
			Message: message,
		})
		return
	}

	for _, cause := range err.Causes {
		collectSchemaViolations(cause, currentPath, printer, violations)
	}
}

func jsonPathFromTokens(tokens []string) string {
	if len(tokens) == 0 {
		return "$"
	}

	var b strings.Builder
	b.WriteByte('$')
	for _, token := range tokens {
		if idx, err := strconv.Atoi(token); err == nil {
			b.WriteString("[")
			b.WriteString(strconv.Itoa(idx))
			b.WriteString("]")
			continue
		}
		if isPathIdentifier(token) {
			b.WriteByte('.')
			b.WriteString(token)
			continue
		}
		b.WriteString("['")
		b.WriteString(strings.ReplaceAll(token, "'", "\\'"))
		b.WriteString("']")
	}
	return b.String()
}

func isPathIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for idx, r := range value {
		if idx == 0 {
			if !(r == '_' || unicode.IsLetter(r)) {
				return false
			}
			continue
		}
		if !(r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return false
		}
	}
	return true
}

func (f *File) Validate() error {
	if f.Version != 1 {
		return fmt.Errorf("version must be 1")
	}
	if f.Jobs == nil {
		return fmt.Errorf("jobs is required")
	}
	if f.InstanceID != "" && !validID.MatchString(f.InstanceID) {
		return fmt.Errorf("instance_id must match %s", validID.String())
	}

	seen := make(map[string]struct{}, len(f.Jobs))
	for idx := range f.Jobs {
		job := &f.Jobs[idx]
		if err := validateJob(*job); err != nil {
			return fmt.Errorf("jobs[%d]: %w", idx, err)
		}

		if job.ID != "" {
			if _, exists := seen[job.ID]; exists {
				return fmt.Errorf("jobs[%d]: duplicate id %q", idx, job.ID)
			}
			seen[job.ID] = struct{}{}
		}
	}

	return nil
}

func (f *File) NormalizeIDs() error {
	if err := f.Validate(); err != nil {
		return err
	}

	// ID generation happens only after full validation so we never persist synthetic
	// identifiers for configs that would still be rejected.
	seen := make(map[string]struct{}, len(f.Jobs))
	for _, job := range f.Jobs {
		// Reserve user-chosen IDs up front so generation never claims one that a
		// later job already spells out.
		if job.ID != "" {
			seen[job.ID] = struct{}{}
		}
	}

	ambiguous := ambiguousReadableIDs(f.Jobs, seen)
	for idx := range f.Jobs {
		job := &f.Jobs[idx]
		if job.ID != "" {
			continue
		}
		job.ID = nextGeneratedID(*job, seen, ambiguous)
		if _, exists := seen[job.ID]; exists {
			return fmt.Errorf("jobs[%d]: duplicate generated id %q", idx, job.ID)
		}
		seen[job.ID] = struct{}{}
	}

	return nil
}

// ambiguousReadableIDs finds the readable IDs that more than one job would
// actually end up claiming. Those jobs all get a digest suffix instead, so that
// which job keeps the short name does not depend on the order they appear in.
//
// A job claims its first readable candidate (name slug, then a descriptive
// command slug) that is neither reserved by an explicit ID nor contested.
// Contesting one slug can push jobs onto their next candidate and create new
// collisions there, so claims are recomputed until no new slug is contested.
// The result depends only on the set of jobs, never on their order.
func ambiguousReadableIDs(jobs []Job, reserved map[string]struct{}) map[string]struct{} {
	candidates := make([][]string, 0, len(jobs))
	for _, job := range jobs {
		if job.ID != "" {
			continue
		}
		candidates = append(candidates, readableGeneratedIDs(job))
	}

	ambiguous := make(map[string]struct{})
	for {
		claims := make(map[string]int, len(candidates))
		for _, list := range candidates {
			for _, candidate := range list {
				_, taken := reserved[candidate]
				_, contested := ambiguous[candidate]
				if !taken && !contested {
					claims[candidate]++
					break
				}
			}
		}

		changed := false
		for candidate, count := range claims {
			if count > 1 {
				ambiguous[candidate] = struct{}{}
				changed = true
			}
		}
		if !changed {
			return ambiguous
		}
	}
}

// readableGeneratedIDs lists the digest-free IDs a job may receive, most
// descriptive first.
func readableGeneratedIDs(job Job) []string {
	out := make([]string, 0, 2)
	if slug := slugify(job.Name); slug != "" {
		out = append(out, slug)
	}
	if slug, weak := runSlug(job.Run); slug != "" && !weak && (len(out) == 0 || out[0] != slug) {
		out = append(out, slug)
	}
	return out
}

// MaxNameLength is the longest job name, in characters, that validation accepts.
const MaxNameLength = 120

func validateJob(job Job) error {
	if utf8.RuneCountInString(job.Name) > MaxNameLength {
		return fmt.Errorf("name must be at most %d characters", MaxNameLength)
	}
	if job.ID != "" && !validID.MatchString(job.ID) {
		return fmt.Errorf("id must match %s", validID.String())
	}
	if err := job.Run.Validate(); err != nil {
		return err
	}
	if len(job.When) == 0 {
		return fmt.Errorf("when is required")
	}
	for _, schedule := range job.When {
		if err := validateSchedule(schedule); err != nil {
			return err
		}
	}
	if strings.TrimSpace(job.TZ) != "" {
		if err := ValidateTimezone(job.TZ); err != nil {
			return err
		}
	}
	if err := validateEnv(job.Env); err != nil {
		return fmt.Errorf("env: %w", err)
	}
	if job.Cwd != "" {
		if err := validateWorkingDirectory(job.Cwd); err != nil {
			return fmt.Errorf("cwd: %w", err)
		}
	}
	if err := validateJitter(job.Jitter); err != nil {
		return fmt.Errorf("jitter: %w", err)
	}
	if err := validateLimits(job.Limits); err != nil {
		return fmt.Errorf("limits: %w", err)
	}
	if err := validateSystemdOverrides(job.Systemd); err != nil {
		return fmt.Errorf("systemd: %w", err)
	}
	if job.OnSuccess != nil {
		if err := validateHook(*job.OnSuccess); err != nil {
			return fmt.Errorf("on_success: %w", err)
		}
	}
	if job.OnFailure != nil {
		if err := validateHook(*job.OnFailure); err != nil {
			return fmt.Errorf("on_failure: %w", err)
		}
	}
	return nil
}

// validateWorkingDirectory accepts the values systemd's WorkingDirectory=
// parser reads back unchanged: "~" or a normalized absolute path. The parser
// takes the rest of the line literally (only % specifiers are escaped when
// rendering), so leading/trailing blanks, a trailing backslash (line
// continuation) and control characters cannot be represented. The directory
// itself may exist only on the target machine.
func validateWorkingDirectory(cwd string) error {
	if cwd == "~" {
		return nil
	}
	if !strings.HasPrefix(cwd, "/") {
		return fmt.Errorf("%q must be an absolute path or \"~\" for the home directory", cwd)
	}
	for _, r := range cwd {
		if unicode.IsControl(r) {
			return fmt.Errorf("%q must not contain control characters such as newlines or tabs", cwd)
		}
	}
	if strings.TrimRightFunc(cwd, unicode.IsSpace) != cwd {
		return fmt.Errorf("%q must not end with whitespace", cwd)
	}
	if strings.HasSuffix(cwd, "\\") {
		return fmt.Errorf("%q must not end with a backslash", cwd)
	}
	for _, part := range strings.Split(cwd, "/") {
		if part == ".." {
			return fmt.Errorf("%q must not contain \"..\" components", cwd)
		}
	}
	return nil
}

// ValidateTimezone checks that tz names an IANA zone systemd can use as a
// calendar suffix. Go's special "Local" name is rejected: omitting tz already
// selects the service manager's local time.
func ValidateTimezone(tz string) error {
	trimmed := strings.TrimSpace(tz)
	if trimmed == "Local" {
		return fmt.Errorf("tz %q is not an IANA time zone; omit tz to use the local time of the service manager", tz)
	}
	if _, err := time.LoadLocation(trimmed); err != nil {
		return fmt.Errorf("tz %q is not a valid IANA time zone", tz)
	}
	return nil
}

func validateJitter(value string) error {
	_, err := ParseJitter(value)
	return err
}

// ParseJitter parses a jitter value. An empty value yields zero. Accepted values
// are positive whole numbers of microseconds, the precision of systemd timers.
func ParseJitter(value string) (time.Duration, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, nil
	}

	duration, err := time.ParseDuration(trimmed)
	if err != nil {
		return 0, fmt.Errorf("must be a valid duration such as \"5m\": %w", err)
	}
	if duration <= 0 {
		return 0, fmt.Errorf("must be greater than 0")
	}
	if duration%time.Microsecond != 0 {
		return 0, fmt.Errorf("must be a whole number of microseconds, the precision of systemd timers")
	}

	return duration, nil
}

func validateLimits(limits *Limits) error {
	if limits == nil {
		return nil
	}

	if trimmed := strings.TrimSpace(limits.MemoryMax); trimmed != "" {
		if !validMemoryMax.MatchString(trimmed) {
			return fmt.Errorf("MemoryMax must be an integer with optional unit (K/M/G/T/P/E) or \"infinity\"")
		}
	}

	if trimmed := strings.TrimSpace(limits.CPUQuota); trimmed != "" {
		if !validCPUQuota.MatchString(trimmed) {
			return fmt.Errorf("CPUQuota must be a percentage such as \"50%%\"")
		}

		quota, err := strconv.ParseFloat(strings.TrimSuffix(trimmed, "%"), 64)
		if err != nil {
			return fmt.Errorf("CPUQuota must be a percentage such as \"50%%\": %w", err)
		}
		if quota <= 0 {
			return fmt.Errorf("CPUQuota must be greater than 0%%")
		}
	}

	if limits.IOWeight != nil {
		if *limits.IOWeight < 1 || *limits.IOWeight > 10000 {
			return fmt.Errorf("IOWeight must be between 1 and 10000")
		}
	}

	return nil
}

func validateSystemdOverrides(overrides *Systemd) error {
	if overrides == nil {
		return nil
	}
	if err := validateSystemdDirectiveSet("service", overrides.Service); err != nil {
		return err
	}
	if err := validateSystemdDirectiveSet("timer", overrides.Timer); err != nil {
		return err
	}
	return nil
}

// validateSystemdDirectiveSet rejects directive names and values that would break
// unit-file syntax: raw directives are written verbatim into the rendered unit, so
// a bad name or an embedded newline silently produces a unit systemd cannot load.
func validateSystemdDirectiveSet(section string, set *SystemdDirectiveSet) error {
	for _, directive := range set.Directives() {
		if !validDirective.MatchString(directive.Name) {
			return fmt.Errorf("%s: directive name %q must match %s", section, directive.Name, validDirective.String())
		}
		if strings.ContainsAny(directive.Value, "\n\r") {
			return fmt.Errorf("%s: directive %q value must not contain newlines", section, directive.Name)
		}
		if strings.ContainsRune(directive.Value, '\x00') {
			return fmt.Errorf("%s: directive %q value must not contain NUL bytes", section, directive.Name)
		}
	}
	return nil
}

func validateHook(hook Hook) error {
	if strings.ContainsRune(hook.Command, '\x00') {
		return fmt.Errorf("command must not contain NUL bytes")
	}
	if strings.TrimSpace(hook.Command) == "" {
		return fmt.Errorf("command is required")
	}
	if err := validateEnv(hook.Env); err != nil {
		return err
	}
	return nil
}

func validateEnv(values map[string]string) error {
	for key, value := range values {
		if !validEnv.MatchString(key) {
			return fmt.Errorf("invalid key %q", key)
		}
		if strings.ContainsRune(value, '\x00') {
			return fmt.Errorf("value for %q must not contain NUL bytes", key)
		}
	}
	return nil
}

func validateSchedule(v string) error {
	value := strings.TrimSpace(v)
	if value == "" {
		return fmt.Errorf("when item cannot be empty")
	}
	_, err := compileScheduleToTimerDirectives(value)
	if err != nil {
		return err
	}
	return nil
}

func nextGeneratedID(job Job, seen, ambiguous map[string]struct{}) string {
	// Candidates run from most to least descriptive: an explicit name, then the
	// program the command actually runs, then a content digest so even opaque jobs
	// get an identifier that is stable across reloads.
	digest := jobDigest(job)
	candidates := make([]string, 0, 4)

	// A readable slug that several jobs want is no longer readable shorthand for any
	// of them, so it is dropped in favour of its disambiguated form.
	claimable := func(candidate string) bool {
		_, contested := ambiguous[candidate]
		return !contested
	}

	nameSlug := slugify(job.Name)
	if nameSlug != "" && claimable(nameSlug) {
		candidates = append(candidates, nameSlug)
	}

	commandSlug, weak := runSlug(job.Run)
	switch {
	case commandSlug == "":
	case weak:
		// A bare `ssh` or `docker` names the tool, not the job, so keep it only in
		// the disambiguated form.
		candidates = append(candidates, withDigestSuffix(commandSlug, digest))
	default:
		if claimable(commandSlug) {
			candidates = append(candidates, commandSlug)
		}
		candidates = append(candidates, withDigestSuffix(commandSlug, digest))
	}

	if nameSlug != "" {
		// Two jobs sharing a name still differ in content; prefer a digest suffix
		// over a positional counter so the ID does not depend on job order.
		candidates = append(candidates, withDigestSuffix(nameSlug, digest))
	}
	candidates = append(candidates, "job-"+digest)

	for _, candidate := range candidates {
		if _, exists := seen[candidate]; !exists {
			return candidate
		}
	}

	fallback := candidates[len(candidates)-1]
	for n := 2; n < 10000; n++ {
		withSuffix := fmt.Sprintf("%s-%d", fallback, n)
		if _, exists := seen[withSuffix]; !exists {
			return withSuffix
		}
	}

	return fallback
}

func slugify(input string) string {
	if strings.TrimSpace(input) == "" {
		return ""
	}
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(input) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == '-', r == '_', r == '.', r == ' ':
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}

	out := strings.Trim(b.String(), "-")
	if out == "" {
		return ""
	}
	if len(out) > 64 {
		out = strings.TrimRight(out[:64], "-")
	}
	if !validID.MatchString(out) {
		return ""
	}
	return out
}

func jobDigest(job Job) string {
	copyJob := job
	copyJob.ID = ""
	copyJob.Run = copyJob.Run.CanonicalArgv()

	if len(copyJob.When) > 1 {
		// Schedule order is not semantically meaningful, so sort before hashing to
		// avoid churning IDs when users reorder equivalent entries.
		sorted := append([]string(nil), copyJob.When...)
		sort.Strings(sorted)
		copyJob.When = sorted
	}

	data, err := yaml.Marshal(copyJob)
	if err != nil {
		return "000000000000"
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12]
}
