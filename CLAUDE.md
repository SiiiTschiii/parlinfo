# Working in this repository

## Pull request descriptions

**Merges are squash-only, and the description becomes the commit message.** The
repository sets `squash_merge_commit_message = PR_BODY`, so whatever is in the
body is what `git log` shows for as long as the project exists — on a commit
whose hash did not exist when the body was written. Two consequences: never
point at a commit hash from the branch, because it is unreachable after the
squash; and write for someone reading `git log` in a year rather than for the
reviewer this week — no "as requested", no narration of what changed between
pushes.

### Every description opens with What, Why and How

Three top-level sections, in that order, on every pull request — no preamble
above them and nothing that pushes them below the fold. A reader who stops after
those three has the change, the reason for it and the shape of the solution.

- **`## What`** — the scope and nature of the change, in a sentence or two: what
  a caller, a user or an operator sees differently once this merges.
- **`## Why`** — the problem, bug or missing behaviour that made the work
  necessary, and the tradeoffs taken along the way: the alternative rejected, the
  constraint that forced the design. This is the part a reader cannot
  reconstruct from the diff, so it is the part worth the most words.
- **`## How`** — the technical approach and the architecture decisions, so a
  reviewer understands the solution before opening the diff. Name the files,
  functions and migrations that carry it.

Then `## Visuals`, before and after images of whatever a reader or visitor will
see differently; see [below](#visuals). When nothing visible changes, the section
still appears and says `No visual change.`

Then `## Testing`, which is required rather than offered: how the change was
verified — commands run, environment, the edge cases covered, and honestly what
was not. A change nobody exercised beyond CI says so; that is information, and
its absence reads as an oversight. Anything a deployer has to do by hand gets
its own section, written as instructions rather than as a diary. Issue and
ticket links go last, on their own line (`Fixes #12`, `Refs #34`) — and a
closing keyword closes that issue on merge, so only write one you mean.

**200 to 400 words.** Past that the decisions a reader came for are buried, and
it is usually "How" that has overrun — the diff already says which lines moved.
Break multi-step logic into bullets rather than a paragraph that has to be read
twice.

### Visuals

A reviewer should be able to judge a change to a vote card, a post or the site
without checking out the branch. Show the same thing twice, rendered from the
merge base and from the branch, so that the code is the only difference:

```markdown
| | Before | After |
|---|---|---|
| Kantonsrat card | ![Tick beside the result](out/before-kantonsrat.jpg) | ![Note instead of a tick](out/after-kantonsrat.jpg) |
```

- **One to three pairs**, the ones that show the change best. Say in a line what
  else changed the same way.
- **Alt text says what to look at.** The body becomes the commit message, where
  the image is only a link, so `## What` still describes the change in words.
- **Post text** goes in as a before and after code block, not as an image.
- **Something new** has no before: write `New` in that cell.
- The images are public. Use fixtures or published votes, never the outreach
  data or anything from `.env`.
- Table and captions do not count towards the 200 to 400 words.

**Vote cards.** Fixtures render offline, and an unchanged card comes out
byte-identical on the same machine, so `diff` lists exactly the cards that
changed. The loop drops the running number from the file names, which shifts when
a fixture is added:

```bash
rm -rf out/before out/after
git fetch origin main
git worktree add --detach out/base "$(git merge-base origin/main HEAD)"
(cd out/base && go run ./cmd/generate_vote_image -out ../before)
go run ./cmd/generate_vote_image -out out/after
for f in out/before/*.jpg out/after/*.jpg; do n=${f##*/}; mv "$f" "${f%/*}/${n#*_}"; done
diff -rq out/before out/after
git worktree remove out/base
```

A fixture added or edited on the branch does not match its counterpart on the
merge base. Render a live vote on both sides instead, with the same
`-jurisdiction`, `-fetch` and `-n`.

**Site.** Before removing `out/base`, build the site on both sides: inside it with
`go run ./cmd/build_site -out ../before/site`, on the branch with
`-out out/after/site`. Then take the page at phone width. The iframe is needed
because headless Chrome lays out no narrower than about 500px and crops the rest:

```bash
for s in before after; do
  echo "<body style='margin:0'><iframe src='$s/site/de/index.html' style='border:0;width:390px;height:1200px'></iframe>" > out/frame.html
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless --hide-scrollbars --window-size=390,1200 --screenshot="$PWD/out/$s-home.png" "file://$PWD/out/frame.html"
done
```

**Upload.** Copy the chosen images to distinct names, refer to them by path in
the body, and pass each one to `gh`, which uploads it and rewrites the path:

```bash
gh pr edit <pr> --body-file body.md --attach out/before-kantonsrat.jpg --attach out/after-kantonsrat.jpg
```

`--attach` also works on `gh pr create` and needs a recent `gh`; if the flag is
missing, run `brew upgrade gh`. Check the rendered description afterwards. When a
later push changes what the images show, take them again.

## Opening a pull request

**Every pull request gets one machine review pass before a human sees it.** The
procedure is [.claude/skills/pr-cycle](.claude/skills/pr-cycle/SKILL.md): request
the Copilot review, wait for CI and that review, implement or argue down each of
its comments, resolve the threads that need nothing further, and bring the
description back in line with the code.

A `PostToolUse` hook in [.claude/settings.json](.claude/settings.json) starts the
cycle on `gh pr create`. On every later push it re-checks CI and the description
only — a pull request gets one Copilot review, at opening; the next read is
Christof's. The skill is the contract, though, not the hook: run `/pr-cycle` by
hand for a pull request that arrived some other way.
