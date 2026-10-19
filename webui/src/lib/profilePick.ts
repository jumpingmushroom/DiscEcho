import type { Candidate, Profile } from './wire';

// autoProfileID is the default rip profile for a disc type: the first
// enabled profile of that type, except DVDs, which pick DVD-Series vs
// DVD-Movie by the candidate's TMDB media type. Returns '' when none match.
export function autoProfileID(
  discType: string,
  profiles: Profile[],
  candidate?: Candidate,
): string {
  const enabled = profiles.filter((p) => p.enabled);
  if (discType === 'DVD') {
    const wantName = candidate?.media_type === 'tv' ? 'DVD-Series' : 'DVD-Movie';
    return enabled.find((p) => p.disc_type === 'DVD' && p.name === wantName)?.id ?? '';
  }
  return enabled.find((p) => p.disc_type === discType)?.id ?? '';
}
