# Requirements traceability

These tests provide evidence for [REQUIREMENTS.md](../REQUIREMENTS.md). Test names are Go functions, grouped by
owning test file; this table is maintained documentation, not an additional coverage gate.

| Requirement | Evidence |
| --- | --- |
| CLI-01: generated commands | `internal/catalog/catalog_test.go`; `internal/cli/tools_test.go`: `TestEveryToolIsACommand`, `TestEveryOverlayNamesWhatTheToolFileHas`, `TestNoToolTakesAReservedName`, `TestCommandsCallTheirTools`; `internal/cli/help_test.go`: `TestSchemaDescribesEveryProductAndCommand`, `TestVersion`, `TestProducts` |
| CLI-02: stateless transport, every product | `internal/mcp/client_test.go`; `internal/cli/tools_test.go`: `TestRPCCommands`, `TestJobRobotAndSignHaveTheirTools`, `TestAnUnknownToolSaysWhatToDo` |
| CLI-03: JSON, diagnostics and outcomes | `internal/cli/tools_test.go`: `TestOutputIsOneLineOrIndented`, `TestStandardErrorIsOneDocumentPerLine`, `TestFailedExchangesSayWhetherToRepeat`, `TestARefusedPublicationKeepsTheDraft`, `TestAnAnswerThatCannotBePrintedIsReported`, `TestARedactedErrorStaysJSON` |
| CLI-04: parsing and confirmation | `internal/cli/tools_test.go`: `TestJSONArgumentsFromFilesAndStandardInput`, `TestLocalRefusalsSendNothing`, `TestLinesThatMeanWhatTheySay`, `TestEveryDestructiveCommandNeedsConfirming` |
| CLI-05: usage skill and offline commands | `internal/cli/skill_test.go`; `internal/cli/tools_test.go`: `TestLocalCommandsNeedNoService`; `internal/cli/help_test.go`: `TestHelp` |
| CLI-06: credentials bound to their address | `internal/cli/credential_test.go`: `TestNoRequestCarriesATokenToAHostItIsNotBoundTo`, `TestAKeptTokenForTheDefaultPlaneGoesNowhereElse`, `TestAnAgentSessionGoesOnlyToTheProxy`, `TestCredentialsAreChosenInOrder`, `TestNoOutputHoldsAToken`, `TestTheControlPlanesRefusals`; `internal/cli/harness_test.go` fails any request with an `Origin` |
| CLI-07: kept tokens | `internal/cli/auth_test.go`: `TestATokenIsKeptInTheKeychainAndNeverAnArgument`, `TestAKeychainThatFailsLeavesTheFile`, `TestTheFileIsTheFallback`, `TestATokenThatCannotBeKeptIsRevoked`, `TestLogoutThatCannotRevoke`, `TestWorkspaces`; `internal/cli/keychain_windows_test.go`; `internal/credentials/store_test.go` |
| CLI-10: transport | `internal/cli/tls_test.go`: `TestOnlyTheHybridExchangeIsOffered`, `TestAClassicalExchangeIsRefused`; `internal/cli/tools_test.go`: `TestRedirectsAreNotFollowed`, `TestLocalhostIsDialledAtALoopbackAddress`, `TestServiceAddresses` |
| CLI-11: the alias | `internal/cli/alias_test.go`: `TestTheAliasRunsSnapHopMaps`, `TestTheAliasRefusesTheAPIKeyFlag`; `cmd/snaphop-maps/main_test.go` |
| CLI-12: proposals and people | `internal/cli/credential_test.go`: `TestAProposalExits8`, `TestOnlyAPersonCanIsARefusal`; `internal/mcp/client_test.go`: `TestAProposalIsNotAFailure` |
| CLI-13: the token command | `internal/cli/auth_test.go`: `TestTheTokenCommand`; `internal/cli/program_test.go`: `TestRunProgram`, `TestATokenCommandRunsForReal` |
| CLI-14: release verification | `internal/cli/release_test.go`: `TestVerifyRelease`, `TestVerifyReleaseRefusals`, `TestALinkOutOfTheReleaseIsNotFollowed` |
| CLI-08 and CLI-09: build and CI | `go.mod`, `Makefile`, `scripts/coverage.sh`, `scripts/ci-local.sh`, `.github/workflows/verify.yml`, `security/test_check.py`; `cmd/snaphop/main_test.go` |

All Go statements must remain covered on each platform CI runs. Product contracts are owned and tested in each
product, not duplicated here.
