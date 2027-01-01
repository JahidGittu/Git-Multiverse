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

  if (lower.includes('api rate limit') || lower.includes('rate limit exceeded')) {
    return 'GitHub API rate limit reached on your current network. Wait a few minutes or retry shortly.';
  }

  if (
    lower.includes('github releases returned http') ||
    lower.includes('update check failed') ||
    lower.includes('checksums.txt returned http') ||
    lower.includes('download failed with http') ||
    lower.includes('github vault auth failed') ||
    lower.includes('github token lacks') ||
    lower.includes('github api http 403')
  ) {
    return raw.replace(/\s*\(exit status \d+\)$/i, '');
  }

  if (
    (/\b403\b/.test(lower) || lower.includes('forbidden')) &&
    (lower.includes('requested url returned error: 403') ||
      lower.includes('push') ||
      lower.includes('git') ||
      lower.includes('remote') ||
      lower.includes('credential') ||
      lower.includes('repository') ||
      lower.includes('write access'))
  ) {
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

  if (lower.includes('gh013') || lower.includes('push protection')) {
    return 'Secret detected (GH013): An unpushed commit contains a secret token or .env file. Use Scrub Unpushed File or gitm push to remove it from unpushed history cleanly.';
  }

  if (lower.includes('gh001') || lower.includes('exceeds github') || lower.includes('large files detected')) {
    return 'File too large (GH001): A staged or unpushed file exceeds GitHub 100 MB limit. Remove it from unpushed commits cleanly and add it to .gitignore.';
  }

  if (lower.includes('saml enforcement') || lower.includes('protected by organization saml')) {
    return 'Organization SAML SSO required: Authorize your GitHub token for this org on GitHub -> Tokens -> Configure SSO.';
  }

  if (lower.includes('without `workflow` scope') || lower.includes('create or update workflow')) {
    return 'Missing workflow scope: Re-authenticate via gitm auth github or update your PAT with the "workflow" permission to push CI files.';
  }

  if (lower.includes('filename too long') || lower.includes('would be replaced by crlf') || lower.includes('lf will be replaced by crlf')) {
    return 'Windows long paths or CRLF ghost diffs detected: Run "Fix Ghost Diffs" in Remotes & Config (or git config --global core.longpaths true).';
  }

  if (lower.includes('detached head') || lower.includes('not currently on a branch')) {
    return 'Detached HEAD: You are not on a branch right now. Run gitm undo or create a recovery branch before committing.';
  }

  if (lower.includes('port 22') && (lower.includes('timed out') || lower.includes('refused'))) {
    return 'SSH port 22 is blocked by your firewall/network. Switch GitHub SSH to port 443 via Diagnose & Fix Error.';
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
