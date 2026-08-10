// Envelope send + ACK/NACK/RESYNC handling for the engine's WebSocket
// connection. Wire types live in src/shared/protocol.ts; this module owns
// the actual socket, seq counter, and rollback-on-NACK behavior. Not yet
// implemented -- see docs/architecture_phase_01.md §5.7, §6.5, §6.6.
export {};
