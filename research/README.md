# Verifier study

Ten pinned implementations received local signed GET requests. The eight measurement sets covered the core request corpus, clock behavior, nonce handling, algorithm handling, HTTPS discovery, outbound connection policy, key lifecycle, and directory faults. Each adapter was first checked with a valid request in a supported format. Seven participated in HTTPS discovery.

[Findings](findings.md) · [Version manifest](verifiers.csv)

The directory-fault experiment included 145 corrupted-signature controls and 137 unpublished-key controls per discovery verifier. All 1,974 were rejected. Repeated-request behavior varied by configuration. Neither result establishes a general security ranking. The aggregate data comes from the CS 6262 study at revision 16db4c1. Run `python3 research/render.py` to regenerate the table.

The gateway keeps a registry mapping each bot to its key source and quota. This addresses a distinction observed in the study: validating a signature and assigning it to the correct identity are separate decisions.
