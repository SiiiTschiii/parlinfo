package x

import (
	"fmt"
	"strings"

	"github.com/siiitschiii/parlinfo/pkg/contacts"
	"github.com/siiitschiii/parlinfo/pkg/imagegen"
	"github.com/siiitschiii/parlinfo/pkg/voteposting/platforms"
	"github.com/siiitschiii/parlinfo/pkg/voteposting/voteformat"
	"github.com/siiitschiii/parlinfo/pkg/votes"
)

// DefaultMaxChars is the X post character limit.
// Free-tier accounts are limited to 280 characters.
// Premium accounts can post up to 2000 (override via <CHANNEL>_X_MAX_CHARS).
const DefaultMaxChars = 280

// XPost holds the formatted text for a single post in an X thread
type XPost struct {
	Text   string
	Images []imagegen.Card // carousel cards to attach, at most xapi.MaxMediaPerTweet
}

// FormatVoteThread creates an X thread for a group of related votes.
// Returns a slice of posts: [0] is the root post, [1:] are replies.
// charLimit sets the per-post character limit (e.g. 280 for free accounts, 2000 for Premium).
//
// Root post contains: header, title, result (single vote), thread hint
// Replies contain: the links, then vote details (counts per vote)
func FormatVoteThread(group []votes.Vote, contactMapper *contacts.Mapper, charLimit int) []*XPost {
	thread, _ := FormatVoteThreadWithCards(group, contactMapper, charLimit)
	return thread
}

// FormatVoteThreadWithCards is FormatVoteThread, also returning for each post
// the index of the carousel card it carries, or platforms.NoCard. See
// platforms.ThreadCards.
func FormatVoteThreadWithCards(group []votes.Vote, contactMapper *contacts.Mapper, charLimit int) ([]*XPost, []int) {
	if len(group) == 0 {
		return nil, nil
	}

	// A Wahlgeschäft gets one notice, not a thread: its only votes are
	// attendance roll calls, so there are no counts to put in replies. This
	// must run before anything below touches voteformat.CountsOf,
	// FormatVoteCounts* or a verdict emoji, none of which mean anything for a
	// headcount. It is checked on the whole group because a second ballot
	// round adds a second roll call to the same business.
	if votes.IsWahlgeschaeftGroup(group) {
		return []*XPost{buildWahlgeschaeftPost(group, charLimit)}, []int{0}
	}

	firstVote := group[0]

	// Common components
	title := voteformat.CleanVoteTitle(firstVote.Title)

	// Tag X handles in the title if contact mapper is provided
	if contactMapper != nil {
		title = contactMapper.TagXHandlesInText(title)
		title = contactMapper.TagXFraktionen(title, firstVote.Jurisdiction)
	}

	// --- Build root post ---
	root, deferred := buildRootPost(group, title, contactMapper, charLimit)

	// --- Build reply posts ---
	// Members the root had no room for lead the thread, then the co-signers:
	// naming them costs a line here, where truncating the title to keep them
	// would have cost the subject of the vote.
	//
	// Tagged like the root's own line. X finds no mentions on its own, so a
	// handle only exists where this puts one — and a member shed from the root
	// for length has done nothing to deserve losing their tag.
	var tag func(string) string
	if contactMapper != nil {
		tag = contactMapper.TagXHandlesInText
	}
	var signatories []string
	for _, b := range voteformat.SignatoryBlocks(group, deferred) {
		signatories = append(signatories, voteformat.PackNames(b, tag, charLimit, weightedLen)...)
	}
	replies, voteStarts := buildReplyPosts(group, signatories, voteformat.LinkLine(group), contactMapper, charLimit)

	thread := make([]*XPost, 0, 1+len(replies))
	thread = append(thread, root)
	thread = append(thread, replies...)

	return thread, platforms.ThreadCards(len(thread), voteStarts, imagegen.ResultCardIndices(group), imagegen.SummaryCardIndex(group), imagegen.StatusCardIndex(group))
}

// replyEntry is one block of reply text: a link block (link) or a block of
// names, both with vote -1, or a vote's counts (starts) or its Fraktion
// breakdown.
type replyEntry struct {
	text   string
	vote   int
	starts bool
	link   bool
}

// buildWahlgeschaeftPost builds the single post reporting that an election
// business was before the chamber: its title, the sentence saying we have no
// result, and the links — no counts, no verdict emoji, no thread.
//
// No contact mapper reaches this text, deliberately. The only name in it is
// the one in the business title, which belongs to the member being replaced,
// and tagging them would notify a person about somebody else's election. See
// voteformat.WahlgeschaeftBody.
func buildWahlgeschaeftPost(group []votes.Vote, charLimit int) *XPost {
	header := fmt.Sprintf("🗳️  %s\n\n", voteformat.PostHeadline(group))
	link := voteformat.LinkLine(group)
	body := voteformat.WahlgeschaeftBody(group)

	fullText := header + body + link
	if weightedLen(fullText) > charLimit {
		// The title gives way, never the sentence: a reader who loses half the
		// business title still has the links, while a reader who loses the
		// sentence is looking at an election post that says nothing about why
		// it reports no result. truncateText appends its own "…", so that
		// comes out of the budget too. The rest is measured in the order it is
		// posted: X's length depends on what surrounds a link, and the
		// attribution's bare domain stops counting as one with the sentence
		// run onto it.
		sentence := voteformat.WahlgeschaeftNoResult
		available := charLimit - weightedLen(header+"\n\n"+sentence+link) - weightedLen("…")
		title := voteformat.CleanVoteTitle(group[0].Title)
		if available > 0 {
			body = truncateText(title, available) + "\n\n" + sentence
		} else {
			body = sentence
		}
		fullText = header + body + link
	}

	return &XPost{Text: fullText}
}

// buildRootPost creates the root post with header, title, result, and thread hint.
// If the title is too long, it is truncated with "…".
func buildRootPost(group []votes.Vote, title string, contactMapper *contacts.Mapper, charLimit int) (*XPost, []votes.Author) {
	header := fmt.Sprintf("🗳️  %s\n\n", voteformat.PostHeadline(group))
	threadHint := "\n\n👇 " + voteformat.W(group[0].Language).ThreadHint
	// What Ja supported sits below the title. Carried with the hint, so the
	// truncation below reserves room for it and shortens the title instead.
	if q := voteformat.QuestionLine(group); q != "" {
		threadHint = "\n" + q + threadHint
	}

	// The label line: what kind of business this is, who filed it, plus the
	// Abstimmungsgegenstand when a lone vote makes that meaningful.
	//
	// Sized against what the title leaves, so a long signatory list sheds names
	// into the thread rather than eating the subject of the vote.
	body := title
	if len(group) == 1 && voteformat.HasVerdict(group[0]) {
		body = fmt.Sprintf("%s %s: %s", voteformat.GetVoteResultEmoji(voteformat.Verdict(group[0])),
			voteformat.GetVoteResultText(group[0].Language, voteformat.Verdict(group[0])), title)
	}
	available := charLimit - weightedLen(header) - weightedLen(threadHint) - weightedLen(body) - 1
	subtitlePrefix, deferred := voteformat.FitAuthorPrefix(group, available, weightedLen)

	// Tagged too, not just the title: for a body whose titles carry no names —
	// Kanton Zürich's never do — this line is the only place a politician is
	// named, so tagging the title alone would tag nobody.
	if contactMapper != nil {
		subtitlePrefix = contactMapper.TagXHandlesInText(subtitlePrefix)
		subtitlePrefix = contactMapper.TagXFraktionen(subtitlePrefix, firstJurisdiction(group))
	}

	if subtitlePrefix != "" {
		body = subtitlePrefix + "\n" + body
	}

	fullText := header + body + threadHint

	// Truncate title if root exceeds limit (rare, only for very long titles)
	if weightedLen(fullText) > charLimit {
		// The label line gives way before the title does: its tail, the
		// Abstimmungsgegenstand, can outrun a whole post on its own. See the
		// same step in the Bluesky formatter.
		if subtitlePrefix != "" {
			resultPrefix := ""
			if len(group) == 1 && voteformat.HasVerdict(group[0]) {
				resultPrefix = fmt.Sprintf("%s %s: ", voteformat.GetVoteResultEmoji(voteformat.Verdict(group[0])),
					voteformat.GetVoteResultText(group[0].Language, voteformat.Verdict(group[0])))
			}
			keep := min(weightedLen(title), minTitleChars)
			// "\n" after the label line, and the title's "…".
			room := charLimit - weightedLen(header) - weightedLen(threadHint) - weightedLen(resultPrefix) - keep - 1 - weightedLen("…")
			subtitlePrefix = voteformat.FitLabelSubject(subtitlePrefix, group, room, weightedLen, truncateText)
		}
		overhead := weightedLen(header) + weightedLen(threadHint) + weightedLen("…")
		if subtitlePrefix != "" {
			overhead += weightedLen(subtitlePrefix) + 1 // +1 for "\n"
		}
		available := charLimit - overhead
		if len(group) == 1 {
			vote := group[0]
			if !voteformat.HasVerdict(vote) {
				title = truncateText(title, available)
				body = title
			} else {
				resultEmoji := voteformat.GetVoteResultEmoji(voteformat.Verdict(vote))
				result := voteformat.GetVoteResultText(vote.Language, voteformat.Verdict(vote))
				prefix := fmt.Sprintf("%s %s: ", resultEmoji, result)
				titleAvailable := available - weightedLen(prefix)
				if titleAvailable > 0 {
					title = truncateText(title, titleAvailable)
				}
				body = prefix + title
			}
		} else {
			body = truncateText(title, available)
		}
		// Reattached for both shapes: the overhead above reserves room for it, so
		// dropping it here shortened the post and lost the line at once.
		if subtitlePrefix != "" {
			body = subtitlePrefix + "\n" + body
		}
		fullText = header + body + threadHint
	}

	// Last resort, for a question line or headline nothing above budgets for:
	// a clipped root still posts, and one over the limit fails the whole run.
	if weightedLen(fullText) > charLimit {
		fullText = truncateText(fullText, charLimit-weightedLen("…"))
	}

	return &XPost{Text: fullText}, deferred
}

// minTitleChars is how much of the title a root keeps before the label line is
// cut to make room for it.
const minTitleChars = 100

// buildReplyPosts creates reply posts with vote details and link.
// Packs entries into replies (≤charLimit).
// The link block leads, and each vote opens a reply of its own.
func buildReplyPosts(group []votes.Vote, signatories []string, linkLine string, contactMapper *contacts.Mapper, charLimit int) ([]*XPost, []int) {

	// Build individual vote entries
	var entries []replyEntry

	// The next step opens the first reply, right under the verdict on the root
	// it follows from. It is about the whole business, like the links below
	// it, and this reply is the one that carries the status card it summarises
	// (see platforms.ThreadCards).
	if next := voteformat.NextStepLine(group); next != "" {
		entries = append(entries, replyEntry{text: next, vote: -1})
	}

	// The links lead the thread. They are about the whole business, not about
	// any one vote, so they sit where a reader meets them first rather than
	// after the last vote — but not on the root, which needs its room for the
	// title, and on Bluesky could not hold them at all.
	if link := strings.Trim(linkLine, "\n"); link != "" {
		entries = append(entries, replyEntry{text: link, vote: -1, link: true})
	}
	// The names the root could not hold come next, so a reader meets them
	// before the tallies rather than after them. Each is at most one post long.
	for _, s := range signatories {
		entries = append(entries, replyEntry{text: s, vote: -1})
	}
	// Then why the thread shows only some of the business's votes, before the
	// first of them.
	if sel := voteformat.SelectionLine(group); sel != "" {
		entries = append(entries, replyEntry{text: sel, vote: -1})
	}

	for i, vote := range group {
		counts := voteformat.CountsOf(vote)
		if len(group) == 1 {
			// Single vote: the counts, headed by the ballot type when it is one
			// worth naming. A lone threshold vote needs that most — there is no
			// sibling beside it to make the lopsided tally look unusual.
			text := voteformat.FormatVoteCountsLong(counts)
			if label := voteformat.TypeLabel(vote.Type); label != "" {
				text = label + "\n" + text
			}
			entries = append(entries, replyEntry{text: text, vote: i, starts: true})
		} else {
			// Multi-vote: subtitle + counts, the subtitle cut to what the
			// rest of the entry leaves of a post.
			prefix := ""
			if voteformat.HasVerdict(vote) {
				// Auswahl: no ✅/❌ prefix
				prefix = voteformat.GetVoteResultEmoji(voteformat.Verdict(vote)) + " "
			}
			rest := "\n" + voteformat.FormatVoteCountsLong(counts)
			if q := voteformat.VoteQuestion(vote); q != "" {
				rest = "\n" + q + rest
			}
			voteTitle := voteformat.FitNumberedSubVoteLabel(vote, i, len(group),
				charLimit-weightedLen(prefix+rest), weightedLen, truncateText)
			if contactMapper != nil {
				// A Fraktion can be named in the subtitle too: "Antrag der
				// AL-Fraktion zu Dispositivziffer 1".
				voteTitle = contactMapper.TagXFraktionen(voteTitle, vote.Jurisdiction)
			}
			if heading := prefix + voteTitle; weightedLen(heading+rest) <= charLimit {
				entries = append(entries, replyEntry{text: heading + rest, vote: i, starts: true})
			} else {
				// The subtitle cannot be cut far enough when the meaning of
				// Ja alone fills the post — 25.059's decree does in French and
				// Italian — and the packer only splits between entries. So
				// the counts go to the next reply rather than past the limit,
				// and the heading is cut only if it cannot fit even alone.
				if weightedLen(heading) > charLimit {
					heading = truncateText(heading, charLimit-weightedLen("…"))
				}
				entries = append(entries,
					replyEntry{text: heading, vote: i, starts: true},
					replyEntry{text: strings.TrimPrefix(rest, "\n"), vote: i})
			}
		}

		// Add Fraktion breakdown as separate entry
		if len(vote.MemberVotes) > 0 {
			fraktionCounts := voteformat.AggregateFraktionCounts(vote)
			if breakdown := voteformat.FormatFraktionBreakdown(fraktionCounts, vote.Language); breakdown != "" {
				entries = append(entries, replyEntry{text: breakdown, vote: i})
			}
		}
	}

	// Pack entries into replies, respecting the character limit.
	// The last reply gets the link appended.
	var replies []*XPost
	var currentEntries []string
	currentLen := 0
	// Each vote opens a reply of its own, so the reply carrying a vote's card
	// talks about that vote and no other. What belongs to no vote — the links
	// and the signatories — may share the first vote's reply, except that in a
	// multi-vote group the links keep a reply to themselves: that first vote's
	// reply carries its card, and the links are not about that vote.
	multiVote := len(group) > 1
	voteStarts := make([]int, len(group))
	currentHasVote, currentHasLink := false, false
	flush := func() {
		if len(currentEntries) > 0 {
			replies = append(replies, &XPost{Text: strings.Join(currentEntries, "\n\n")})
		}
		currentEntries, currentLen = nil, 0
		currentHasVote, currentHasLink = false, false
	}

	for _, e := range entries {
		entryLen := weightedLen(e.text)
		if e.starts && (currentHasVote || (multiVote && currentHasLink)) {
			flush()
		}
		separatorLen := 0
		if len(currentEntries) > 0 {
			separatorLen = 2 // "\n\n" between entries
		}
		if currentLen+separatorLen+entryLen > charLimit && len(currentEntries) > 0 {
			flush()
			separatorLen = 0
		}

		if e.starts {
			voteStarts[e.vote] = len(replies)
		}
		currentHasVote = currentHasVote || e.vote >= 0
		currentHasLink = currentHasLink || e.link
		currentEntries = append(currentEntries, e.text)
		currentLen += separatorLen + entryLen
	}
	flush()

	return replies, voteStarts
}

// truncateText truncates a string to X's weighted length maxLen, adding "…".
// Callers subtract the ellipsis from maxLen themselves.
func truncateText(s string, maxLen int) string {
	truncated := strings.TrimRight(truncateToWeighted(s, maxLen), " \n")
	return truncated + "…"
}

// firstJurisdiction is the jurisdiction a group is posted for; every vote in
// one shares it.
func firstJurisdiction(group []votes.Vote) string {
	if len(group) == 0 {
		return ""
	}
	return group[0].Jurisdiction
}
