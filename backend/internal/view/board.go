// Package view projects the lossless AST into the flat view model streamed
// to the frontend: the BOARD_LOAD_META JSON frame plus binary geometry
// buffers.
package view

// BufferRole is the closed set of geometry buffer roles. Stride is
// the number of float32 elements per record for that role.
type BufferRole string

// The closed set of buffer roles; see each comment for its stride layout.
const (
	RoleTraces   BufferRole = "traces"   // stride 7: x1,y1,x2,y2,width,net_id,layer_mask
	RoleArcs     BufferRole = "arcs"     // stride 8: x1,y1,mx,my,x2,y2,width,net_id
	RoleVias     BufferRole = "vias"     // stride 6: x,y,diameter,drill,net_id,layer_mask
	RoleGraphics BufferRole = "graphics" // stride 6: x1,y1,x2,y2,width,kind
	RolePads     BufferRole = "pads"     // stride 12
	// RoleSilk stride 6: local_x1,local_y1,local_x2,local_y2,width,layer_mask.
	// layer_mask uses the same bit convention as pads/segments/vias (1
	// F.SilkS, 2 B.SilkS) -- see extractSilk's own doc comment. Grew from
	// stride 5 (no layer_mask) so real per-layer visibility could
	// distinguish which side a footprint's silk actually sits on, instead
	// of inferring it from the whole footprint's own flip state.
	RoleSilk BufferRole = "silk"
	// RoleCourtyard stride 6: local_x1,local_y1,local_x2,local_y2,width,
	// layer_mask (1 F.CrtYd, 2 B.CrtYd) -- same shape and convention as
	// RoleSilk. New role: courtyard geometry previously existed server-side
	// only for bbox math (courtyardPoints) and was never sent to the
	// client, which rendered a synthetic bounding-box rectangle instead of
	// the real polygon.
	RoleCourtyard BufferRole = "courtyard"
	RoleZoneFill  BufferRole = "zone_fill" // stride 2: x,y (concatenated rings, split by hole_indices)
)

// PadShape is the closed pad shape enum. Shape 6 (custom) is
// approximated by bounding box in Phase 1.
type PadShape int

// The closed set of pad shapes.
const (
	PadShapeRect      PadShape = 1
	PadShapeCircle    PadShape = 2
	PadShapeOval      PadShape = 3
	PadShapeRoundRect PadShape = 4
	PadShapeTrapezoid PadShape = 5
	PadShapeCustom    PadShape = 6
)

// Source describes the source file's own format metadata, preserved
// verbatim and never rewritten (see
// docs/architecture/kicad-format-and-parsing.md's "Version support: a
// real, cited allowlist, not a guess").
type Source struct {
	KicadVersion string `json:"kicad_version"`
	Generator    string `json:"generator"`
	Units        string `json:"units"`
	YAxis        string `json:"y_axis"`
}

// Layer is one entry of the layer table.
type Layer struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// BufferManifestEntry describes one binary geometry frame that follows the
// BOARD_LOAD_META frame.
type BufferManifestEntry struct {
	ID     int        `json:"id"`
	Role   BufferRole `json:"role"`
	Layer  *string    `json:"layer"`
	Stride int        `json:"stride"`
	Count  int        `json:"count"`
}

// TextItem is a rendered text element: a footprint text or a board text.
// Phase 1 does not edit text.
type TextItem struct {
	Kind      string     `json:"kind,omitempty"` // footprint texts only: "reference" | "value" | "user"
	Text      string     `json:"text"`
	At        [3]float64 `json:"at"`
	Height    float64    `json:"height"`
	Thickness float64    `json:"thickness"`
	Layer     string     `json:"layer"`
	Mirror    bool       `json:"mirror"`
}

// FootprintMeta is one entry of BoardLoadMeta.Footprints. uuid is the wire
// identity; ref is a display label only (see
// docs/architecture/session-and-protocol.md's "The object model: UUID is
// identity, `ref` is a label") and must never be used to key or target a
// mutation.
type FootprintMeta struct {
	UUID      string     `json:"uuid"`
	Ref       string     `json:"ref"`
	Value     string     `json:"value"`
	Layer     string     `json:"layer"`
	Flipped   bool       `json:"flipped"`
	Pos       [3]float64 `json:"pos"` // x, y, angle
	BBox      [4]float64 `json:"bbox"`
	PadRange  [2]int     `json:"pad_range"`
	SilkRange [2]int     `json:"silk_range"`
	// CourtyardRange indexes into the "courtyard" buffer, same file-walk-
	// order range convention as PadRange/SilkRange.
	CourtyardRange [2]int     `json:"courtyard_range"`
	PadNumbers     []string   `json:"pad_numbers"`
	Texts          []TextItem `json:"texts"`
	// Locked mirrors kicad.FootprintLocked, the same check session.Apply
	// enforces before MOVE/ROTATE/FLIP (NackLocked). Sent so the client can
	// show a footprint is locked up front -- as a selectable-but-not-
	// draggable state and a visible indicator -- instead of the only
	// evidence being a NACK after a failed round trip.
	Locked bool `json:"locked"`
}

// Zone describes one zone fill's placement in the zone_fill buffer.
// hole_indices matches earcut's own contract exactly.
type Zone struct {
	BufferID    int    `json:"buffer_id"`
	Layer       string `json:"layer"`
	NetID       int    `json:"net_id"`
	HoleIndices []int  `json:"hole_indices"`
	Unfilled    bool   `json:"unfilled"`
	RuleArea    bool   `json:"rule_area"`
}

// Warning is a non-fatal ingest finding surfaced to the UI, e.g.
// DUPLICATE_REF or CUSTOM_PAD_APPROXIMATED.
type Warning struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// BoardLoadMeta is the BOARD_LOAD_META JSON frame: the first
// frame of BOARD_LOAD, followed by N binary geometry frames and a
// BOARD_LOAD_END{doc_version} frame.
type BoardLoadMeta struct {
	Type            string                `json:"type"` // "BOARD_LOAD_META"
	ProtocolVersion int                   `json:"protocol_version"`
	DocVersion      uint64                `json:"doc_version"`
	Source          Source                `json:"source"`
	WriteAccess     bool                  `json:"write_access"`
	Nets            map[string]string     `json:"nets"`
	Layers          []Layer               `json:"layers"`
	Buffers         []BufferManifestEntry `json:"buffers"`
	Footprints      []FootprintMeta       `json:"footprints"`
	BoardTexts      []TextItem            `json:"board_texts"`
	Zones           []Zone                `json:"zones"`
	// TraceUUIDs/ViaUUIDs are index-aligned with the "traces"/"vias"
	// buffers' records (view.Traces/view.Vias) -- the same "flat metadata
	// array indexed in file-walk order" idea as FootprintMeta.PadRange
	// indexing into the "pads" buffer, just without a range since each
	// segment/via is its own record. Lets the client address a
	// pre-existing (already-in-the-file) trace/via the same way it already
	// addresses footprints and session-created objects.
	TraceUUIDs []string  `json:"trace_uuids"`
	ViaUUIDs   []string  `json:"via_uuids"`
	Warnings   []Warning `json:"warnings"`
	// LastCommandID is the highest session_commands command_id logged for
	// this project so far (store.CommandLog.MaxCommandID, migration
	// 0009_command_id.sql, ISS-01) -- 0 if nothing has been logged yet.
	// Lets a reconnecting client learn the server's real last-applied
	// command identity, independent of its own (per-connection, restarts-
	// at-1) seq counter.
	LastCommandID uint64 `json:"last_command_id"`
}
