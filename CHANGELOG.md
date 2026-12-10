# Changelog

## [0.9.0](https://github.com/d0whc3r/agent-brain/compare/v0.8.0...v0.9.0) (2026-12-10)


### Features

* add searchable documentation to GitHub Pages ([3b25b7f](https://github.com/d0whc3r/agent-brain/commit/3b25b7fc3dfaad790092f48377fa6c5709a68772))
* **agents:** add ub-mode checks to brain-reviewer ([407e721](https://github.com/d0whc3r/agent-brain/commit/407e721399c9132e9d5d9aceee50fb4003969451))


### Bug Fixes

* **deps:** update module github.com/google/jsonschema-go to v0.4.4 ([e519b19](https://github.com/d0whc3r/agent-brain/commit/e519b195b54c29d6d4f4276fcb5325d4897a5d70))
* **deps:** update module golang.org/x/text to v0.45.0 ([1f69c40](https://github.com/d0whc3r/agent-brain/commit/1f69c408e9bcafbfac11097486f1e58ee66ff1b7))

## [0.8.0](https://github.com/d0whc3r/agent-brain/compare/v0.7.0...v0.8.0) (2026-12-08)


### Features

* add PR batch and DoD maintenance workflows ([6c5e979](https://github.com/d0whc3r/agent-brain/commit/6c5e97914eac6bfb442769bc37e4a582249cec18))


### Bug Fixes

* **deps:** update module github.com/modelcontextprotocol/go-sdk to v1.9.1 ([8f36f25](https://github.com/d0whc3r/agent-brain/commit/8f36f2521d7a0e7c0399fd8dd576cf10aec24a4a))

## [0.7.0](https://github.com/d0whc3r/agent-brain/compare/v0.6.1...v0.7.0) (2026-12-07)


### Features

* **chrome:** allow Google sign-in flags and per-scope MCP args ([6327789](https://github.com/d0whc3r/agent-brain/commit/6327789d57b7f64dd9dedf3646b5bccfcd65139f))

## [0.6.1](https://github.com/d0whc3r/agent-brain/compare/v0.6.0...v0.6.1) (2026-12-02)


### Bug Fixes

* **install:** read /releases/latest before the release list ([096033f](https://github.com/d0whc3r/agent-brain/commit/096033ff8da7621e1ce1eae25e50998746ab0d7c))

## [0.6.0](https://github.com/d0whc3r/agent-brain/compare/v0.5.0...v0.6.0) (2026-12-02)


### ⚠ BREAKING CHANGES

* the brain no longer runs on Node. Install it with the curl installer or a release archive, and run brain install.

### Features

* port the brain to one Go binary and ship it as release archives ([#29](https://github.com/d0whc3r/agent-brain/issues/29)) ([0b03af0](https://github.com/d0whc3r/agent-brain/commit/0b03af0378cec47f48653e1a145fe3be3c79846c))

## [0.5.0](https://github.com/d0whc3r/agent-brain/compare/v0.4.1...v0.5.0) (2026-12-02)


### Features

* **agents:** add brain-home-refiner and run it first in brain-care ([b99c068](https://github.com/d0whc3r/agent-brain/commit/b99c0689fc06905ce7946bd1dbbf7862fb78617e))
* **agy:** install the brain as an agy plugin with the MCP servers, session hook, rules, and skills ([7fb2101](https://github.com/d0whc3r/agent-brain/commit/7fb21013346cac55fd48203c496a881253ce4468))
* **install:** add a curl installer that asks where to install and which tools to set up ([3fa1263](https://github.com/d0whc3r/agent-brain/commit/3fa126303ec58c94a29a5c935ff1d24d0b8e76d4))
* **site:** add the GitHub Pages site with use cases, flows, privacy, and terms, and an MIT license ([041d41d](https://github.com/d0whc3r/agent-brain/commit/041d41d0eb941d0e92b6aae6a0a32966be864b24))
* **update:** add brain update and a behind-origin notice in the session hook ([753f27a](https://github.com/d0whc3r/agent-brain/commit/753f27a38f0eb99fc9cee7d11dada79d81e593d2))


### Bug Fixes

* **agents:** check the git date of expired candidates and grep decision notes by name in brain-home-refiner ([880ebaf](https://github.com/d0whc3r/agent-brain/commit/880ebaf94dd6fbeb8f75e3f25e5d6796e77340e6))
* **deps:** resolve cross-spawn 7.1.2 and minimatch 11.0.10 ([0b53610](https://github.com/d0whc3r/agent-brain/commit/0b53610f351af43b177f550794b8cbdfb5b18bcf))
* **home:** warn about tracked changes outside the layout and rebase a dirty home ([a925177](https://github.com/d0whc3r/agent-brain/commit/a9251773955ceac9d4c60bc2d78a3fa299954cef))

## [0.4.1](https://github.com/d0whc3r/agent-brain/compare/v0.4.0...v0.4.1) (2026-12-02)


### Bug Fixes

* **cli:** require --bin-dir for installed write and reject unknown flows flags ([f2bb996](https://github.com/d0whc3r/agent-brain/commit/f2bb996af72a5f1cd13e5232dad2685daafbbe17))
* **dod:** block git network auth in checks and catch more git forms ([dd82ce0](https://github.com/d0whc3r/agent-brain/commit/dd82ce0396ceb37635d9be155281a3d41d69fa71))
* **dod:** catch git global options in the guard and fingerprint staged files ([37c2f2a](https://github.com/d0whc3r/agent-brain/commit/37c2f2ad7dcbe41ff132cecac1b3584186e63685))
* **home:** sync only the brain paths and refuse a brain checkout ([185fdbb](https://github.com/d0whc3r/agent-brain/commit/185fdbbf23518eaf0bf18f3fcad70930a83f1fed))
* **install:** fail on a failed MCP check and keep user files and servers ([51c99f9](https://github.com/d0whc3r/agent-brain/commit/51c99f9584cb920db32520baf60f1713da18dacc))
* **install:** keep user git rules and chrome server, verify the checkout ([c4bd5f9](https://github.com/d0whc3r/agent-brain/commit/c4bd5f92381ff2dea1e40028c2edd20e66741a63))
* **mcp:** follow the store contract and hash every imported module ([3e01ec1](https://github.com/d0whc3r/agent-brain/commit/3e01ec10a8ad09bb06e13a1572826f34a1a09f5a))
* **premise:** fail on a broken config and reject newlines in premise text ([081f1ce](https://github.com/d0whc3r/agent-brain/commit/081f1ce876b1445c38eddcb23a859b631203a67f))
* **premise:** one store contract for seen, delete, and scope; refuse symlinks ([b0195e1](https://github.com/d0whc3r/agent-brain/commit/b0195e19882288225c7102edc953f98d2dbd957f))
* skills ([00e3fb0](https://github.com/d0whc3r/agent-brain/commit/00e3fb08d99ab8d8f68628e8f9713c22031db9bf))
* **skills:** pin the skills CLI and harden catalog and workspace reads ([44ab0ec](https://github.com/d0whc3r/agent-brain/commit/44ab0ecf51e6d75aeb2a15ac6fc81eb9f05629e4))
* **skills:** refuse internal skill names and keep $& in Chrome paths ([3f3fffb](https://github.com/d0whc3r/agent-brain/commit/3f3fffba35611b5880ea10d41ce2b268124ebe67))
* **worktrees:** never mark a worktree merged without a base ref ([8393081](https://github.com/d0whc3r/agent-brain/commit/8393081236fab3206c8f30b29485072c219fd344))
* **worktrees:** show the real parent without origin and skip bad flow names ([8eb615a](https://github.com/d0whc3r/agent-brain/commit/8eb615a3b292bb3f997f78a39c7f042677544aa2))

## [0.4.0](https://github.com/d0whc3r/agent-brain/compare/v0.3.0...v0.4.0) (2026-11-05)


### Features

* keep one DoD per task with brain dod --task and brain dod list ([48334b8](https://github.com/d0whc3r/agent-brain/commit/48334b8df0c239e99b1036634d22659ffa62d4be))


### Bug Fixes

* run third-party skills through pnpm dlx, not npx ([f4768e5](https://github.com/d0whc3r/agent-brain/commit/f4768e52829781d9609b7581ad4acbc1f1be106c))

## [0.3.0](https://github.com/d0whc3r/agent-brain/compare/v0.2.1...v0.3.0) (2026-10-28)


### ⚠ BREAKING CHANGES

* the brain no longer reads memory/, dod/, flows of the user, or brain.config.json from the checkout. Before you pull, clone this version into a new folder, run scripts/install.sh there, and run brain home migrate --from <old checkout> --apply.

### Features

* add brain-web-researcher, a read-only web research agent ([e4ea60a](https://github.com/d0whc3r/agent-brain/commit/e4ea60a7f3a5b4397632162c77f3797a18c368a3))
* give each scope its own Chrome profile through brain chrome-mcp ([bafdaa8](https://github.com/d0whc3r/agent-brain/commit/bafdaa8ed55414af85219d5fc5df835969de2758))
* install the brain home from your git repo, and document the sync ([181fee1](https://github.com/d0whc3r/agent-brain/commit/181fee17a14b46428a9c1fa255585473813e3d26))
* keep the user data in a brain home outside the checkout ([e514ca6](https://github.com/d0whc3r/agent-brain/commit/e514ca632a9f3d4eff6a1849aa4f7d8af9c9f456))
* name the chrome-devtools server and the screenshot folder of the scope at session start ([d2ed71b](https://github.com/d0whc3r/agent-brain/commit/d2ed71b56e3524e11ef87d1b478bcfdc29dccd3f))
* pin Node 24 and pnpm 12.15.0 through devEngines ([ed663df](https://github.com/d0whc3r/agent-brain/commit/ed663dff61831f97f58e6bc9ebe794a6229b3a55))
* sync the brain home with brain home sync, and pull it at session start ([a41e64a](https://github.com/d0whc3r/agent-brain/commit/a41e64a9388a151644320a24dbefccc68454219f))


### Bug Fixes

* write the trigger phrases of brain-learn in English ([d8618a8](https://github.com/d0whc3r/agent-brain/commit/d8618a8dea1abafdbd86e58f6cac2491521ebe2e))

## [0.2.1](https://github.com/d0whc3r/agent-brain/compare/v0.2.0...v0.2.1) (2026-10-26)


### Bug Fixes

* update third-party skills with -a codex --copy, not npx skills update ([0512d6d](https://github.com/d0whc3r/agent-brain/commit/0512d6dd90cfcde4a593003ef21afac52ae9554b))

## [0.2.0](https://github.com/d0whc3r/agent-brain/compare/v0.1.0...v0.2.0) (2026-10-26)


### Features

* add the skip-generated-files premise ([4947459](https://github.com/d0whc3r/agent-brain/commit/4947459b65f0e88efffff4dae22d97062743175b))
* serve brain-premises with MCP SDK v2 ([13120c6](https://github.com/d0whc3r/agent-brain/commit/13120c6ff50f4ae4bcbfef73c0a163643548277b))
* ship the brain-lsp language server plugin ([a82a151](https://github.com/d0whc3r/agent-brain/commit/a82a1510138c5de472b6062249e7a827c17efa21))
* version the brain with semver and release it with release-please ([5b06e75](https://github.com/d0whc3r/agent-brain/commit/5b06e7544a57702b5f1ff517e91781d55cc53d5d))


### Bug Fixes

* install the dependencies before the skills check in update-skills ([1a2b601](https://github.com/d0whc3r/agent-brain/commit/1a2b601d7c5bb21b54f6cc048e6fb9f2a1839e77))
