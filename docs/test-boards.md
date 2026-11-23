# Test boards

The repository does not contain real board files. Many tests run against real KiCad designs and skip
themselves when the files are absent. To run them:

```bash
make test-boards     # or ./scripts/fetch-test-boards.sh
```

This downloads the boards below into `backend/testdata/boards/` (gitignored), each pinned to a commit and
verified by SHA-256.

| Name | Source | License |
| --- | --- | --- |
| `small` | [michaelruppe/FSAE](https://github.com/michaelruppe/FSAE) `TSALv3/TSALv3.kicad_pcb` | MIT |
| `medium` | [Ottercast/OtterCastAudioV2](https://github.com/Ottercast/OtterCastAudioV2) `OtterCastAudioV2.kicad_pcb` | MIT |
| `mountaineer` | [k0swe/mountaineer](https://github.com/k0swe/mountaineer) `mountaineer.kicad_pcb` | CC-BY-4.0 |

Each board belongs to its authors and keeps its own license. They are fetched at your request and are not
redistributed by this repository.

Tests that need schematics, EasyEDA exports or boards beyond these three also skip. The eval harness
(`make ai-eval`) and the `-baseline` mode of `cmd/aieval` take any `.kicad_pcb` files you place in
`backend/testdata/boards/`.
