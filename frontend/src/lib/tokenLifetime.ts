/** The longest a new token may be valid, in words: whole days, or hours below one. */
export function fmtMaxLifetime(seconds: number): string {
  const days = Math.floor(seconds / 86400);
  if (days >= 1) return days === 1 ? '1 day' : `${days} days`;
  const hours = Math.max(1, Math.floor(seconds / 3600));
  return hours === 1 ? '1 hour' : `${hours} hours`;
}
