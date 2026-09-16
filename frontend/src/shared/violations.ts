/**
 * Shared shape for a DRC/ERC-style finding, whichever side produced it: a
 * real kicad-cli batch pass (backend/cmd/server/drc.go, netlist.go) or a
 * live, client-side check (engine/liveChecks.ts and friends). Both sides
 * already agreed on this exact shape independently (DrcViolation/
 * ErcViolation in ui/api.ts were byte-for-byte identical types before this
 * file existed) -- one definition instead of two.
 */
export interface ViolationItem {
  description: string;
  uuid: string;
  on_canvas: boolean;
  pos: { x: number; y: number };
}

export interface Violation {
  description: string;
  // Real kicad-cli DRC/ERC output's full severity vocabulary isn't
  // independently verified here (backend/cmd/server/drc.go passes it
  // through as a plain string) -- don't narrow this to "error" | "warning"
  // on a guess. Client-generated live violations only ever set one of
  // those two, but the type stays honest about what real batch output
  // could contain.
  severity: string;
  type: string;
  items: ViolationItem[];
}
