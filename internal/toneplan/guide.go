package toneplan

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/mopemope/fretty/internal/config"
	"github.com/mopemope/fretty/internal/library"
)

type guideRequest struct {
	Style string `json:"style,omitempty"`
	Query string `json:"query"`
	Amp   *Ref   `json:"amp"`
	Cab   *Ref   `json:"cab"`
}

// GuideResult extends guide and discovery replies.
type GuideResult struct {
	Status     string  `json:"status"`
	NextAction string  `json:"next_action"`
	Message    string  `json:"message"`
	Candidates []Asset `json:"candidates"`
	HasMore    bool    `json:"has_more"`
	Link       string  `json:"link,omitempty"`
}

var digestPattern = regexp.MustCompile("^[0-9a-f]{64}$")

func (q guideRequest) valid() bool {
	if _, ok := styles[q.Style]; q.Style != "" && !ok {
		return false
	}
	if clean(q.Query) != q.Query || q.Query != "" && q.Amp != nil && q.Amp.downloaded() {
		return false
	}
	for _, r := range []*Ref{q.Amp, q.Cab} {
		if r != nil && (!digestPattern.MatchString(strings.TrimPrefix(r.ID, downloadPrefix)) || !digestPattern.MatchString(r.SHA)) {
			return false
		}
	}
	if q.Cab != nil && (q.Cab.downloaded() || q.Amp == nil || q.Amp.Role != "amp_head" || q.Cab.Role != "cab") {
		return false
	}
	return q.Amp == nil || slices.Contains([]string{"", "要確認", "amp_cab", "amp_head"}, q.Amp.Role)
}

func guidance(status, action, message string) Result {
	return Result{Version: 1, Code: "ok", GuideResult: &GuideResult{Status: status, NextAction: action, Message: message}}
}

func guideError(err error, action, message string) Result {
	r := guidance(err.Error(), action, message)
	r.Code = r.Status
	return r
}

// Guide uses a fresh snapshot for each call. Only verified receipts supply a saved role.
func Guide(ctx context.Context, data []byte) Result {
	return guide(ctx, data, false)
}

func guide(ctx context.Context, data []byte, prepare bool) Result {
	var q guideRequest
	if Decode(data, &q) != nil || !q.valid() {
		return InvalidRequest("guide")
	}
	kind := "nam"
	if q.Cab != nil {
		kind = ""
	}
	cfg, c, err := catalog(ctx, kind)
	switch err {
	case nil, NoMatch:
	case ConfigError:
		return guideError(err, "check_config", "Check fretty config paths and the device configuration.")
	case cancelled:
		return guideError(err, "retry", "Request cancelled.")
	default:
		return guideError(libraryError, "check_library", "Check folder access and Library exclusions.")
	}
	available := false
	if c != nil {
		_, available = c.NAMFolder()
	}
	if q.Amp != nil {
		// Explicit selection can come from any configured search root.
		return selectedGuide(ctx, c, q, cfg.Audio, prepare)
	}
	if cfg.ModelDir == "" {
		return guidance("model_dir_unset", "configure_folder", "For Library set model_dir in the device configuration. For a new NAM use tone_discover or ask to check tone_downloads.")
	}
	if !available {
		return guidance("model_dir_missing", "check_folder", "Create or correct the configured NAM folder and refresh with F5.")
	}
	r := rankedGuide(ctx, c, q.Query, cfg.Audio)
	if !prepare || len(r.Candidates) != 1 || r.Status != "candidates" {
		return r
	}
	a := r.Candidates[0]
	if a.Role != "amp_cab" || !exactName(a.Name, q.Query) {
		return r
	}
	q.Amp = &a.Ref
	return selectedGuide(ctx, c, q, cfg.Audio, true)
}

func reselect() Result {
	return guidance(Changed.Error(), "reselect", "Search again and reselect the current files.")
}

func confirmRole() Result {
	return guidance(Unknown.Error(), "confirm_role", "Does the selected capture include a cabinet (Full Rig), or is it a Head?")
}

func selectedGuide(ctx context.Context, c *library.Catalog, q guideRequest, audio config.Audio, prepare bool) Result {
	amp := *q.Amp
	a := Resolver{Catalog: c}
	e, _, err := a.referencedEntry(ctx, amp, "nam")
	if ctx.Err() != nil {
		return guideError(cancelled, "retry", "Request cancelled.")
	}
	if err != nil {
		if amp.downloaded() {
			return guidance(Changed.Error(), "reselect", "Run tone_downloads again and confirm the current file.")
		}
		return reselect()
	}
	filter := searchFilter{audio: audio}
	if rank, _ := newGuideQuery(q.Query).relevance(filter.fields(e)); rank == 0 {
		return broaden()
	}
	if amp.Role == "" || amp.Role == "要確認" {
		if amp.downloaded() || e.Role == "" {
			return confirmRole()
		}
		amp.Role = e.Role
	}
	if e.Role != "" && amp.Role != e.Role {
		return guidance("role_conflict", "check_import", "The selected role conflicts with the verified import. Check the capture and its receipt.")
	}
	if amp.Role == "amp_head" && q.Cab == nil {
		return guidance(Missing.Error(), "select_cab", "Search local IRs with tone_search and confirm a cabinet IR, or add one manually.")
	}
	base := PlanSpec{Version: 1, Amp: amp, Cab: q.Cab}
	specs := comparison(base, q.Style)
	if prepare {
		return a.evaluate(ctx, specs)
	}
	plan, _ := a.resolvePlans(ctx, specs)
	if plan.Code == Changed.Error() {
		return reselect()
	}
	if plan.Code != "ok" {
		return guidance(plan.Code, "check_assets", "Check model and cabinet compatibility before comparing.")
	}
	r := guidance("ready", "evaluate", "Compare the original, bass cut and treble cut offline using only plan_result.")
	if q.Style != "" {
		r.Message = "Compare the two style variations and the flat reference offline using only plan_result."
	}
	r.PlanResult = &plan
	return r
}

func broaden() Result {
	return guidance(NoMatch.Error(), "broaden_search", "Try fewer terms or an empty query.")
}

// Only a literal name can authorize automatic selection. Translations,
// partial matches and other metadata are suggestions.
func exactName(name, query string) bool {
	query = strings.TrimSpace(query)
	return query != "" && name != "" && (strings.EqualFold(name, query) || strings.EqualFold(name, query+".nam") || strings.EqualFold(name+".nam", query))
}

var toneTerms = strings.NewReplacer(
	"クリーン", "clean", "クランチ", "crunch", "ハイゲイン", "high gain", "メタル", "metal",
	"ロック", "rock", "ブルース", "blues", "ジャズ", "jazz", "ウォーム", "warm", "暖かい", "warm", "温かい", "warm",
	"ブライト", "bright", "明るい", "bright", "ディストーション", "distortion", "オーバードライブ", "overdrive",
	"high-gain", "high gain", "highgain", "high gain",
)

func normalized(s string) string { return toneTerms.Replace(strings.ToLower(s)) }

type guideQuery struct {
	raw, phrase string
	words       []string
}

func newGuideQuery(query string) guideQuery {
	words := strings.Fields(normalized(query))
	return guideQuery{raw: query, phrase: strings.Join(words, " "), words: words}
}

// Whole fields outrank words, then substrings. Keep the matched word count
// separately so we can suggest the closest alternatives on a miss.
func (q guideQuery) relevance(fields []string) (rank, matched int) {
	if exactName(fields[0], q.raw) {
		return 4, 0
	}
	words := q.words
	if len(words) == 0 {
		return 1, 0
	}
	var textFields strings.Builder
	size := len(fields)
	for _, field := range fields {
		size += len(field)
	}
	textFields.Grow(size)
	withExtension := q.phrase + ".nam"
	for _, field := range fields {
		if field == "" {
			continue
		}
		start := textFields.Len()
		toneTerms.WriteString(&textFields, strings.ToLower(field))
		part := textFields.String()[start:]
		if part == q.phrase || part == withExtension {
			return 3, len(words)
		}
		textFields.WriteByte(' ')
	}
	text := textFields.String()
	for _, word := range words {
		if strings.Contains(text, word) {
			matched++
		}
	}
	if matched < len(words) {
		return 0, matched
	}
	// Only full matches need token boundaries to break ties.
	tokens := strings.Fields(text)
	for _, word := range words {
		if !slices.Contains(tokens, word) {
			return 1, matched
		}
	}
	return 2, matched
}

func rankedGuide(ctx context.Context, c *library.Catalog, query string, audio config.Audio) Result {
	const limit = 4 // Three candidates plus one to establish HasMore.
	q := newGuideQuery(query)
	filter := searchFilter{audio: audio}
	var ranks [5][]Asset
	bestPartial := 0
	var alternatives []Asset
	available, changedMatch := false, false
	for _, e := range c.Entries {
		if ctx.Err() != nil {
			return guideError(cancelled, "retry", "Request cancelled.")
		}
		if e.Kind != "nam" {
			continue
		}
		fields := filter.fields(e)
		score, matched := q.relevance(fields)
		// Path order settles ties. Keep looking for higher ranks.
		if score > 0 && len(ranks[score]) == limit {
			continue
		}
		if score == 0 && (matched < bestPartial || matched == bestPartial && len(alternatives) >= limit) {
			continue
		}
		a, err := candidate(e, fields[0], audio)
		if err != nil {
			changedMatch = changedMatch || score > 0
			continue
		}
		available = true
		if score == 0 {
			if matched > bestPartial {
				bestPartial = matched
				alternatives = nil
			}
			alternatives = append(alternatives, a)
			continue
		}
		ranks[score] = append(ranks[score], a)
		if len(ranks[4]) == limit || len(q.words) == 0 && len(ranks[1]) == limit {
			break
		}
	}
	matches := slices.Concat(ranks[4], ranks[3], ranks[2], ranks[1])
	if len(matches) == 0 && changedMatch {
		return guidance(Changed.Error(), "check_import", "Check the matching NAM and its import record before searching again.")
	}
	if !available {
		r := guidance("no_nam", "find_online", "No local NAM. Open link, check the terms and download one Amp + Cab NAM. Then run tone_downloads to choose it without importing.")
		r.Link = toneLink(query, audio)
		return r
	}
	if len(matches) == 0 {
		if bestPartial > 0 || len(alternatives) == 1 {
			r := guidance("alternatives", "select_model", "No full match. Ask before using an alternative. Resubmit the chosen amp without query.")
			if bestPartial == 0 {
				r.Message = "No match. This is the only local candidate. Ask before using it and resubmit amp without query."
			}
			return withCandidates(r, alternatives)
		}
		r := broaden()
		r.Link = toneLink(query, audio)
		return r
	}
	r := confirmRole()
	if len(matches) > 1 || matches[0].Role != "要確認" {
		r = guidance("candidates", "select_model", "Choose a metadata match. Playback has not been checked.")
	}
	return withCandidates(r, matches)
}

func withCandidates(r Result, matches []Asset) Result {
	r.Count = min(3, len(matches))
	r.HasMore = len(matches) > r.Count
	r.Candidates = matches[:r.Count]
	return r
}
