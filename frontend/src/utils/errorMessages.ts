/**
 * Translates raw OS, Go, Git CLI, and HTTP error strings into plain-English
 * explanations so developers immediately see what went wrong without decoding error numbers.
 */
export function humanizeError(rawInput: unknown): string {
  const raw = String(rawInput ?? '').replace(/^Error:\s*/i, '').trim();
  if (!raw) return 'Something went wrong while running this action.';

  const lower = raw.toLowerCase();

  // Extract "Permission to org/repo denied to user" cleanly when present
  const deniedMatch = raw.match(/Permission to\s+([^\s]+)\s+denied to\s+([^\s.]+)/i);
  if (deniedMatch) {
    return `Push blocked: Git tried pushing as '${deniedMatch[2]}' to '${deniedMatch[1]}'. Rebind push login or update your token for this project.`;
  }

  if (/\b403\b/.test(lower) || lower.includes('forbidden')) {
    return 'Push blocked (access denied): Cached OS login belongs to a different account. Use Diagnose & Fix Error or Rebind Push Login.';
  }

  if (
    /\b401\b/.test(lower) ||
    lower.includes('authentication failed') ||
    lower.includes('invalid username or password') ||
    lower.includes('logon failed') ||
    lower.includes('bad credentials')
  ) {
    return 'Login rejected: Your Access Token (PAT) is invalid or expired. Update it in Accounts & Rules.';
  }

  if (lower.includes('repository not found') || /\b404\b/.test(lower) || lower.includes('http 404')) {
    return 'Repository not found or access denied: Check the remote URL or ensure this account has write access.';
  }

  if (lower.includes('permission denied (publickey)') || lower.includes('publickey')) {
    return 'SSH key rejected: Host could not verify your SSH key. Check or upload your SSH key under Accounts & Rules -> SSH Keys.';
  }

  if (lower.includes('author identity unknown') || lower.includes('please tell me who you are')) {
    return 'Missing commit author: Choose your Git name and email (pick an account and apply it to this project or everywhere).';
  }

  if (lower.includes('index.lock') || lower.includes('another git process')) {
    return 'Repository is busy: Another Git process holds a lock file (.git/index.lock). Wait for it to finish or remove stale lock files.';
  }

  if (lower.includes('gpg failed to sign')) {
    return 'Commit signing failed: GPG could not sign this commit. Verify your GPG key ID and gpg-agent passphrase cache.';
  }

  if (lower.includes('non-fast-forward') || lower.includes('fetch first') || lower.includes('[rejected]')) {
    return 'Push rejected because GitHub has newer commits you do not have yet. Pull changes first, then push again.';
  }

  if (lower.includes('gitmultiverse') && (lower.includes('pre-commit') || lower.includes('blocked commit'))) {
    return 'Blocked by Email Guard: Your active Git email does not match this project.';
  }

  if (lower.includes('exit status 128') || lower.includes('not a git repository')) {
    return 'Not a Git repository: This folder does not contain a valid .git folder or has broken Git settings.';
  }

  if (
    lower.includes('could not resolve host') ||
    lower.includes('unable to access') ||
    lower.includes('dial tcp') ||
    lower.includes('connection timed out')
  ) {
    return 'Network error: Unable to reach the Git server. Check your internet connection or VPN/proxy settings.';
  }

  if (lower.includes('unstaged changes') || lower.includes('uncommitted changes') || lower.includes('dirty')) {
    return 'Working tree has uncommitted edits. Commit or stash your changes first before modifying commit history.';
  }

  if (lower.includes('already exists')) {
    return 'Already exists: A profile, folder, or target item with this name already exists.';
  }

  if (lower.includes('already contains a .git')) {
    return 'Cannot move .git up because the parent folder already has its own .git repository.';
  }

  // Strip trailing Go wrapper noise like " (exit status 1)" cleanly
  return raw.replace(/\s*\(exit status \d+\)$/i, '').replace(/:\s*exit status \d+$/i, '');
}
