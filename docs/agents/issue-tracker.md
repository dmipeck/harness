# Issue tracker: Linear project harness

Issues and specs for this repo live in the Linear project **harness** (`P-ME-1`) on team **ME**. Pull requests and code stay on GitHub (`dmipeck/harness`). Do not open or close GitHub issues for skill work.

Skills create, list, and fetch issues in that project on team `ME`.

## Project

| Field | Value |
| --- | --- |
| Name | harness |
| Identifier | `P-ME-1` |
| URL | https://linear.app/dmipeck/project/harness-b30aa41c956a |
| Team | David Peck, key `ME` |
| Workspace | https://linear.app/dmipeck |

Issue identifiers look like `ME-123`. `P-ME-1` is the project, not an issue. `issue(id:)` and mutations accept either an issue identifier or the issue UUID.

Do not invent a different team, project, or credential. Resolve GraphQL UUIDs from these records when a mutation needs them:

```graphql
query {
  organization { id name urlKey }
  teams(filter: { key: { eq: "ME" } }) { nodes { id key name } }
  projects(filter: { name: { eq: "harness" } }) {
    nodes { id name url teams { nodes { key } } }
  }
}
```

## Integration

Prefer the connected Linear integration when it is available in the session (Linear MCP tools present and authenticated). A connected `linear` CLI is equivalent.

With the connected integration:

- **Create**: create the issue on team `ME` (or `David Peck`) in project `harness` or `P-ME-1`.
- **List**: list issues with team `ME` and project `harness` or `P-ME-1`.
- **Fetch**: get the issue by identifier (`ME-123`), UUID, or `linear.app` URL, and confirm it belongs to project `harness` on team `ME`.

If the connected Linear integration is not available, fall back to Linear GraphQL:

- Endpoint: `POST https://api.linear.app/graphql`
- Credential: read the personal API key from the environment variable `LINEAR_API_KEY`. Send it as the raw `Authorization` header value (no `Bearer` prefix). Never print, log, or commit the key.
- OAuth access tokens, if that is what the session has instead, use `Authorization: Bearer <token>`.

If neither the connected Linear integration, a connected CLI, nor `LINEAR_API_KEY` is available, stop and report the missing access. Do not fall back to GitHub issues.

## Conventions

These GraphQL conventions apply on the `LINEAR_API_KEY` fallback path. Send JSON `{ "query": "...", "variables": { ... } }` to the GraphQL endpoint. Check the `errors` array even on HTTP 200.

```bash
curl -sS https://api.linear.app/graphql \
  -H "Content-Type: application/json" \
  -H "Authorization: ${LINEAR_API_KEY}" \
  --data '{"query":"query { viewer { id name } }"}'
```

- **Create an issue**: `issueCreate` with `teamId` for team `ME`, `projectId` for project `P-ME-1` / `harness`, and `title`. Put the markdown body in `description`. Pass `labelIds` when labels are known. Without `stateId`, Linear uses the team's default backlog (or Triage, if that feature is on).

```graphql
mutation($input: IssueCreateInput!) {
  issueCreate(input: $input) {
    success
    issue { id identifier title url project { id name } team { key } }
  }
}
```

- **Read an issue**: query `issue(id:)` for identifier, title, description, url, state, assignee, labels, comments, parent, children, relations, inverseRelations, project, and team. Confirm the issue is in project `harness` (`P-ME-1`) on team `ME`.

```graphql
query($id: String!) {
  issue(id: $id) {
    id identifier title description url
    state { id name type }
    assignee { id name }
    labels { nodes { id name } }
    comments { nodes { id body createdAt user { name } } }
    parent { id identifier title }
    children { nodes { id identifier title subIssueSortOrder assignee { id } state { type } } }
    relations { nodes { id type relatedIssue { id identifier state { type } } } }
    inverseRelations { nodes { id type issue { id identifier state { type } } } }
    project { id name }
    team { id key name }
  }
}
```

- **List issues**: query `issues` with an `IssueFilter`. Scope to team `ME` and project `harness` / `P-ME-1` (`team: { key: { eq: "ME" } }`, `project: { name: { eq: "harness" } }`). Filter open work with `state: { type: { nin: ["completed", "canceled"] } }`. Filter by label with `labels: { some: { name: { eq: "ready-for-agent" } } }`. Paginate with `first` / `after` and `pageInfo.endCursor`.

```graphql
query($filter: IssueFilter!, $after: String) {
  issues(filter: $filter, first: 50, after: $after) {
    pageInfo { hasNextPage endCursor }
    nodes {
      id identifier title description url
      state { name type }
      assignee { id name }
      labels { nodes { name } }
      parent { identifier }
      project { id name }
      team { key }
    }
  }
}
```

- **Make an issue a sub-issue of a parent**: set `parentId` to the parent UUID or identifier on `issueCreate`, or `issueUpdate` with `{ parentId: "<parent>" }` afterwards. Linear's native parent link is the canonical representation. Keep the child in the same project.

- **Comment on an issue**: `commentCreate` with `issueId` and markdown `body`.

```graphql
mutation($input: CommentCreateInput!) {
  commentCreate(input: $input) { success comment { id } }
}
```

- **Apply / remove labels**: look up label UUIDs on team `ME` (`team(id:) { labels { nodes { id name } } }`). If a required label is missing, create it with `issueLabelCreate` (`name`, and `teamId` for a team label). Apply or remove with `issueUpdate` using `addedLabelIds` or `removedLabelIds`. Do not replace the whole `labelIds` list unless every intended label is included. Triage role strings are the ones in `triage-labels.md` (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`). Wayfinder uses `wayfinder:map` and `wayfinder:<type>` the same way.

- **Close**: Linear closes by workflow state, not by a separate close command. Load team `ME` states (`team(id:) { states { nodes { id name type } } }`), pick a state whose `type` is `completed` (usually named Done), then `issueUpdate` with that `stateId`. Post the closing explanation with `commentCreate` first when a skill asks for a close comment. Use a `canceled` state only when the skill means canceled or rejected rather than done.

```graphql
mutation($id: String!, $input: IssueUpdateInput!) {
  issueUpdate(id: $id, input: $input) {
    success
    issue { id identifier state { name type } }
  }
}
```

## Pull requests as a triage surface

**PRs as a request surface: no.** _(Set to `yes` if this repo treats external PRs as feature requests; `/triage` reads this flag.)_

Pull requests stay on GitHub. Issues stay in the Linear project `harness` on team `ME`. A Linear identifier (`ME-123`) is an issue. A GitHub `#42` is a pull request unless the maintainer says otherwise.

When set to `yes`, PRs run through the same labels and states as issues, using the `gh pr` equivalents:

- **Read a PR**: `gh pr view <number> --comments` and `gh pr diff <number>` for the diff.
- **List external PRs for triage**: `gh api --paginate 'repos/{owner}/{repo}/pulls?state=open' --jq '.[] | select(.author_association | IN("OWNER","MEMBER","COLLABORATOR") | not) | {number, title, author: .user.login, author_association, labels: [.labels[].name]}'`.
- **Comment / label / close**: `gh pr comment`, `gh pr edit --add-label`/`--remove-label`, `gh pr close`.

## When a skill says "publish to the issue tracker"

Create a Linear issue in project `harness` (`P-ME-1`) on team `ME` (see **Create an issue**). Specs and tickets are Linear issues, not GitHub issues and not markdown files in this repo.

When publishing several tickets, create them in dependency order (blockers first) so later tickets can reference real identifiers. If the source was an existing issue, make each ticket a sub-issue of that parent. Apply the `ready-for-agent` triage label unless instructed otherwise. Set blocking edges as in **Blocking** below.

## When a skill says "fetch the relevant ticket"

Read the Linear issue as in **Read an issue** above. Accept an identifier, UUID, or `linear.app` URL. The ticket should live in project `harness` on team `ME`.

## Wayfinding operations

Used by `/wayfinder`. The **map** is a single Linear issue in project `harness` on team `ME`, with **child** issues as tickets.

- **Map**: a single issue labelled `wayfinder:map`, holding the Destination / Notes / Decisions-so-far / Not yet specified / Out of scope body. Create it with `issueCreate` (including `projectId`) and the `wayfinder:map` label id.
- **Child ticket**: an issue whose `parentId` is the map (see **Make an issue a sub-issue of a parent**). Labels: `wayfinder:<type>` (`research` / `prototype` / `grilling` / `task`). Once claimed, the ticket is assigned to the driving dev.
- **Blocking**: Linear's **native issue relations**, the canonical, UI-visible representation. If A blocks B, run:

```graphql
mutation($input: IssueRelationCreateInput!) {
  issueRelationCreate(input: $input) {
    success
    issueRelation { id type }
  }
}
```

  with `issueId` = A, `relatedIssueId` = B, and `type: blocks`. On the blocked issue, read blockers from `inverseRelations` where `type` is `blocks` (the relation's `issue` is the blocker). Where a relation cannot be created, fall back to a `Blocked by: ME-1, ME-2` line at the top of the child description. A ticket is unblocked when every blocker is in a `completed` or `canceled` state.
- **Frontier query**: load the map's children, drop any whose state type is `completed` or `canceled`, drop any with an open blocker (an `inverseRelations` `blocks` source that is still open, or an open identifier in a `Blocked by` line), drop any with an assignee. Remaining tickets are the frontier; first in `subIssueSortOrder` (map order) wins.
- **Claim**: `issueUpdate` with `assigneeId` set to `viewer { id }`. This is the session's first write.
- **Resolve**: `commentCreate` with the answer, then close as in **Close**, then append a context pointer (gist + link) to the map's Decisions-so-far by updating the map description.
