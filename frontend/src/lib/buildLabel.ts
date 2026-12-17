// Commits the servers report when a build wasn't stamped with one.
const UNKNOWN_COMMITS = new Set(['', 'none', 'unknown']);

// A Go pseudo-version (v0.0.0-<time>-<commit>) names a commit, not a tag.
const PSEUDO_VERSION = /^v0\.0\.0-/;

function isTagged(version: string): boolean {
  return !['', 'dev', '0.0.0', '(devel)'].includes(version) && !PSEUDO_VERSION.test(version);
}

/** The build as the footer shows it: "v1.2.3 · abc1234" for a release, only
 * the short commit for an untagged build, '' when neither is known. */
export function buildLabel(version = '', commit = ''): string {
  const v = version.trim();
  const c = commit.trim();
  const shortCommit = UNKNOWN_COMMITS.has(c) ? '' : c.slice(0, 7);
  if (!isTagged(v)) return shortCommit;
  return [v, shortCommit].filter(Boolean).join(' · ');
}
