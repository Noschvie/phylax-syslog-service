# Go port: working documents

Working documents and status reports written during the port of the service from Node.js to Go (phases 0 to 5). They record the state at the time and are not updated; some numbers in them are outdated (e.g. test counts, the Go version). The current state is described in the [architecture](../architecture.md) and [development](../development.md) documents, the decisions in the [design](../design/service-go-design-v0.2.md).

| Document | Content |
| --- | --- |
| [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md) | Plan and progress of the phases |
| [PHASE_0_REPORT.md](PHASE_0_REPORT.md) | Golden corpus, contract tests, `LOG_FORMAT` |
| [PHASE_1_STATUS.md](PHASE_1_STATUS.md) | Go skeleton: configuration, logger, parser, HTTP API |
| [PHASE_2_STATUS.md](PHASE_2_STATUS.md) | Black-box process tests |
| [PHASE_3_STATUS.md](PHASE_3_STATUS.md) | Receiver, dispatcher, file writer |
| [PHASE_5_PROGRESS.md](PHASE_5_PROGRESS.md) | Docker image, CI |
| [STATUS_SUMMARY.md](STATUS_SUMMARY.md) | Summary of the first port session |
| [DOCKER_TEST_GUIDE.md](DOCKER_TEST_GUIDE.md) | Testing the feature branch image with Docker |

The gaps found after the merge of the first port were closed in #70 to #75 (health, metrics, logger limits, retention, heartbeat, parser and line format, rotation, configuration) and verified against the Node.js implementation before it was removed.
