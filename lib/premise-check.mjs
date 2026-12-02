import { validScope } from "./scope.mjs";

export const strengths = new Set(["always", "never", "prefer"]);
// A candidate waits for repeats in seen. Reviews apply only active premises.
export const statuses = new Set(["active", "candidate"]);
// One seen entry: date, repo, and origin. A correction comes from the user, a defect from a review.
const seenPattern = /^\d{4}-\d{2}-\d{2} [A-Za-z0-9._*-]+ (correction|defect)$/u;
// A scope is a slug from brain.config.json, or "*" for every scope.
const scopePattern = /^(\*|[a-z0-9]+(-[a-z0-9]+)*)$/u;
const sourcePattern = /^([A-Za-z0-9._-]+\/)*[A-Za-z0-9._-]+\.md$/u;
const secretPatterns = [
  /(api[_-]?key|token|secret|authorization)\s*[:=]\s*\S{8,}/iu,
  /\b(ghp_|gho_|github_pat_|xox[abp]-)[A-Za-z0-9_-]{8,}/u,
  /\bsk-(ant-)?[A-Za-z0-9_-]{20,}/u,
  /\bAKIA[0-9A-Z]{16}\b/u,
  /password\s*[:=]\s*\S{8,}/iu,
];

// delete is the only way to drop a premise, so add and update keep status active or candidate.
export function checkPremise(premise, config) {
  checkText(premise.text);
  if (!strengths.has(premise.strength)) {
    throw new Error(`strength must be always, never, or prefer, not ${JSON.stringify(premise.strength)}`);
  }
  if (!statuses.has(premise.status)) {
    throw new Error(
      `status must be active or candidate, not ${JSON.stringify(premise.status)}. Use delete to drop a premise`,
    );
  }
  if (!premise.seen.every((entry) => validSeen(entry))) {
    throw new Error("seen entries must be YYYY-MM-DD REPO correction|defect, with a real date");
  }
  if (!validScopeName(premise.scope, config)) {
    throw new Error('scope must be a scope name from brain.config.json, or "*" for every scope');
  }
  if (!validRepos(premise.repos)) {
    throw new Error('repos must contain at least one repo name. Use "*" for every repo');
  }
  // The source is a note inside the brain, so the premise stays readable where only the brain is.
  if (premise.source && !validSource(premise.source)) {
    throw new Error(
      "source must be a relative path to a Markdown note inside the brain, such as memory/decisions/<file>.md",
    );
  }
}

function checkText(text) {
  if (typeof text !== "string" || text.trim() === "") {
    throw new Error("text must be one sentence, not empty");
  }
  if (/[\r\n\u2028\u2029\u0085]/u.test(text)) {
    throw new Error("text must be one line, with no line break");
  }
  rejectSecret(text);
}

function validSeen(entry) {
  return typeof entry === "string" && seenPattern.test(entry) && realDate(entry.slice(0, 10));
}

function validScopeName(scope, config) {
  return typeof scope === "string" && scopePattern.test(scope) && validScope(scope, config);
}

function validRepos(repos) {
  return (
    Array.isArray(repos) && repos.length > 0 && repos.every((repo) => typeof repo === "string" && repo.trim() !== "")
  );
}

function validSource(source) {
  return sourcePattern.test(source) && !source.includes("..");
}

// realDate rejects a date such as 2026-13-01 or 2026-02-30, which stats cannot age.
function realDate(date) {
  const time = Date.parse(date);
  return !Number.isNaN(time) && new Date(time).toISOString().slice(0, 10) === date;
}

function rejectSecret(text) {
  if (secretPatterns.some((pattern) => pattern.test(text)) || text.includes("BEGIN PRIVATE KEY")) {
    throw new Error("premise text looks like a secret");
  }
}
