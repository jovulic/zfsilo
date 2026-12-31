# Changelog

## [0.4.1](https://github.com/jovulic/zfsilo/compare/v0.4.0...v0.4.1) (2026-12-31)


### Bug Fixes

* add ExecutorBuilder seam, harden command wrappers and remove lib/try ([8b11de4](https://github.com/jovulic/zfsilo/commit/8b11de43aed72a8850c7ffac46bb2cc8bd3c3f3f))
* address before-archive review findings for fix-storage-and-converters ([74ef5a6](https://github.com/jovulic/zfsilo/commit/74ef5a6c1dad6fced5553e91835d1ad6281fcbcf))
* fix encryption hooks, sqlite defaults and log filtering ([a994e42](https://github.com/jovulic/zfsilo/commit/a994e423d4bbc966358550e4c3394ec32df18cea))
* fix host and volume converters and regenerate goverter output ([80e3dab](https://github.com/jovulic/zfsilo/commit/80e3dabb2419edcebdea4b6340e9d5adc77ea8cd))
* fix volume syncer probes, endpoint resolution, ordering and concurrency ([07e5bb0](https://github.com/jovulic/zfsilo/commit/07e5bb0f5f5ed8f37d2d6a15a548aa9acb77ed25))
* harden volume lifecycle rollback, orphan cleanup, host checks, and path validation ([8ee8655](https://github.com/jovulic/zfsilo/commit/8ee8655f0ab64f16744cf745790a73d3eacb8d0e))
* harden zfs.VolumeExists, mount.IsMounted, and fs.WaitForDevice error handling ([02877c8](https://github.com/jovulic/zfsilo/commit/02877c8507418ecd0b698a967cfcfca189ad036c))
* keep SyncVolumes workers running on internal timeouts and map them to CodeInternal ([b130d98](https://github.com/jovulic/zfsilo/commit/b130d9885ac2e2a20211fea975ff7abf7b2a0758))
* persist zero-value updates, transact host and volume writes and pin server host ([8e41390](https://github.com/jovulic/zfsilo/commit/8e4139006d993e3423d2a9ac5469738ca6954616))
* preserve CSI transport in VolumeContext across unpublish and re-attach ([a063d0d](https://github.com/jovulic/zfsilo/commit/a063d0d7f6c7daaeede8418ed96f65a6ab81f7fe))
* retry transient SQLite busy errors during WireDatabase open ([6cda760](https://github.com/jovulic/zfsilo/commit/6cda76077c0af0aa3fda493b27b6f34cfa3a2b68))
* separate volume lifecycle writes from OS calls, add locking and fix invariants ([f5d3e5b](https://github.com/jovulic/zfsilo/commit/f5d3e5bc9818f5860c3a11081e5437ed4d0736c8))


### Documentation

* add project documentation and alloy lifecycle model ([6d7e13e](https://github.com/jovulic/zfsilo/commit/6d7e13e082c3ee1e0ee3cca38addf44af7b1e906))
* model server_host unpinning in Alloy and update lifecycle, storage, operations, and CSI docs ([9de3bc6](https://github.com/jovulic/zfsilo/commit/9de3bc668f191268bde3e90e81b1955ea4a8d98b))
* prefer single-line focused commits without scopes in SOURCE ([1aa0efa](https://github.com/jovulic/zfsilo/commit/1aa0efadc3953bd4c4faa2e9644dfdeb7bc291b4))
* remove emojis ([9b459ed](https://github.com/jovulic/zfsilo/commit/9b459ed90b4fdfea19517da58778dc2d85cdfae8))
* update lifecycle, storage, transports docs and Alloy model ([2a64d0d](https://github.com/jovulic/zfsilo/commit/2a64d0dc52c390e4c48255d30f564c62bb8a6ff2))
* update readme and add agent and contributor guides ([2b637a9](https://github.com/jovulic/zfsilo/commit/2b637a9d53aaa5f568801b40900acacf88c2bb1b))
* update source, delivery, api and decision docs for hermetic nix checks ([9cc3e80](https://github.com/jovulic/zfsilo/commit/9cc3e80bf657b2bf1d8caa513ea24e1bbff17798))
* update storage, security and decision docs for sqlite and converters ([dddf650](https://github.com/jovulic/zfsilo/commit/dddf6503a33453e0d1bf197d3e9d5f2c931df4f3))


### Tests

* fix vacuous sync probe tests and add shared-host lock and teardown coverage ([b9e8b3a](https://github.com/jovulic/zfsilo/commit/b9e8b3a9d3114ffc742d56e4f58ce6961d19a96c))
* remove export_test shims, disable testpackage and test sync via Sync ([0a6f1df](https://github.com/jovulic/zfsilo/commit/0a6f1df396fccbba4e98f25b3ac1b35e235df20b))
* split service persistence tests into sibling files ([3070e0e](https://github.com/jovulic/zfsilo/commit/3070e0eb1368e268b1f3134535c37a7aad7fefc7))


### Build Changes

* add hermetic flake checks and fix flake and ci workflows ([892736a](https://github.com/jovulic/zfsilo/commit/892736a7e64c5370ea06a3b6263a4f1237e1db30))
* make api, app and csi nix builds hermetic ([badfde0](https://github.com/jovulic/zfsilo/commit/badfde03a3fb66c3353fcf9043481ffef5f56da8))


### Development Changes

* address before-archive review findings for fix-tooling-and-ci ([cf29f61](https://github.com/jovulic/zfsilo/commit/cf29f61d96af68e46bc970cf086798868d0d26dc))
* fix lint and formatting issues and enable api and lib linting ([d8af3c8](https://github.com/jovulic/zfsilo/commit/d8af3c8ce47725e296becade53a636fae0eda883))
* **openspec:** initialize generated agent commands and skills ([429d0ae](https://github.com/jovulic/zfsilo/commit/429d0aecd5e7be4590d8c237140af1553f76dd54))
* update flake dev shell, justfile and check workflow ([4a1a546](https://github.com/jovulic/zfsilo/commit/4a1a546bd606fa6192b2a6dc0b5ed3d43560364a))


### Removals

* remove unused .gemini OpenSpec files ([9c46097](https://github.com/jovulic/zfsilo/commit/9c46097980010d642a4949424484d149a3428f90))

## [0.4.0](https://github.com/jovulic/zfsilo/compare/v0.3.1...v0.4.0) (2026-06-01)


### Features

* **api:** add host resource and service ([6ad13cf](https://github.com/jovulic/zfsilo/commit/6ad13cf66bdffe41b57802c25c48058b57b04c81))
* **api:** introduce stage and unstage to volumes ([16b3713](https://github.com/jovulic/zfsilo/commit/16b37136a388acbaca7f596ff7264980e37c48a2))
* **api:** update zfsilo spec to support a transport option and better naming ([0a99a0d](https://github.com/jovulic/zfsilo/commit/0a99a0d1242e1daf13c1369c97d1cd6fb68bc58c))
* **app:** change to use ids rather than building off a host object ([682e126](https://github.com/jovulic/zfsilo/commit/682e1261110881a8e4834254b24c612d7458a0cc))
* **app:** generate DHCHAP keys for nvmeof ([06d0006](https://github.com/jovulic/zfsilo/commit/06d000639cf2f93e2cd8097b960dc3fc3a662519))
* **app:** implement host service ([aa1f4fc](https://github.com/jovulic/zfsilo/commit/aa1f4fcfe0634e456dd2dfbc1cb97fa653cd8a7c))
* **app:** implement volume stage and unstage ([8140b74](https://github.com/jovulic/zfsilo/commit/8140b747062428f96edf6673f8e02e86c8e9c7cb))
* **app:** intorduce nvmeof command package ([b70e080](https://github.com/jovulic/zfsilo/commit/b70e080329f98c297dd1d37ad26ea6e5a2306907))
* **app:** iscsi to have optional passwords and use host ([8f8482a](https://github.com/jovulic/zfsilo/commit/8f8482aa1099a52b2d29ae87439343f492383892))
* **app:** update service volume and sync with transport handling and nvmeof support ([ddb675d](https://github.com/jovulic/zfsilo/commit/ddb675d8cd2bf93e17e2ef2457614b5801b9543d))
* **app:** update volume database schema with transport and new names ([6d86cad](https://github.com/jovulic/zfsilo/commit/6d86cad2623db146981c99d17fc7558fd0519707))
* **csi:** add transport support to csi and update tests for both transports ([2f74a6d](https://github.com/jovulic/zfsilo/commit/2f74a6da2350a7e2dd6c7536f6fda5d85cfb5a6d))
* **csi:** implement volume stage and unstage ([d2eb4f5](https://github.com/jovulic/zfsilo/commit/d2eb4f5ea72263994beec3b601f5efa317e7acf5))
* **csi:** switch from client ids to host ids ([a208989](https://github.com/jovulic/zfsilo/commit/a208989f2a3a9ed1de52f8bf908a499e86466f42))
* **lib:** create cryptoutil package ([5e21f6c](https://github.com/jovulic/zfsilo/commit/5e21f6c5fedaf1743184801cb3d616d72d3221bd))
* update nixpkgs to 26.05 ([d9dd2a8](https://github.com/jovulic/zfsilo/commit/d9dd2a8d258f0fe3902f28938060e7b5b30f34f9))


### Bug Fixes

* **api:** status is not required in the volume ([7377eca](https://github.com/jovulic/zfsilo/commit/7377eca0053f690f520ad583d3d19c842972baf8))
* **app,csi:** fix linting errors ([824831f](https://github.com/jovulic/zfsilo/commit/824831f371cf118e33fe515d0ae14aa51ab4c4d3))
* **app:** csi test fixes ([df4c82e](https://github.com/jovulic/zfsilo/commit/df4c82e21e4dc057946e2cf349f33ef3fa02935a))
* **app:** fix linting errors ([0d07cdf](https://github.com/jovulic/zfsilo/commit/0d07cdfa0ac1fb01d71f72d9c941942c567e0e52))
* **app:** fix nvmeof tests ([c2f1582](https://github.com/jovulic/zfsilo/commit/c2f15822f86839507569a0c5b8fcb361e08e5e21))
* **app:** fix string escaping in nvmeof ([2de50e5](https://github.com/jovulic/zfsilo/commit/2de50e5cf5a49a78645ab2f086ff21386403a237))
* **app:** update converter tests ([8283775](https://github.com/jovulic/zfsilo/commit/82837755ff39abee35d6acf7c54f5c4d42f4935c))
* **app:** use serial to get a stable device id for nvmeof ([f4843e9](https://github.com/jovulic/zfsilo/commit/f4843e9331078408bff60338086b865d8ac82c4e))
* **csi:** csi test related fixes ([19e7d81](https://github.com/jovulic/zfsilo/commit/19e7d81f581f804689ddec1020bcc0617270b1de))
* **csi:** linting errors ([2179d4a](https://github.com/jovulic/zfsilo/commit/2179d4a902ddb9450b4e31eab5537faadfad8ddd))


### Documentation

* **app:** add pacakge comment to host package ([fca689d](https://github.com/jovulic/zfsilo/commit/fca689d586da61aaa5bb1af8aca06e0b78c7e16a))
* update readme to mention both iscsi and nvme-of ([b68bf51](https://github.com/jovulic/zfsilo/commit/b68bf512278640069c4501f156db17f4c28470d9))
* update repo description in readme ([2a52133](https://github.com/jovulic/zfsilo/commit/2a521335702c4323e5fc9486023c6d2026d40eed))


### Styles

* **app:** fix formatting in literal test ([f8efc87](https://github.com/jovulic/zfsilo/commit/f8efc87ca5f9e7f265bc9a22b2db20dbfce9b432))
* **csi:** run format ([ccbbd98](https://github.com/jovulic/zfsilo/commit/ccbbd989c8a503003c31dbbd8a43803c98fc1241))


### Code Refactoring

* **csi:** rename mapper to util ([7027f4f](https://github.com/jovulic/zfsilo/commit/7027f4fffb633c28ec78c77965c73aaebdd882f7))


### General Changes

* add dev_build to justfile ([a34e689](https://github.com/jovulic/zfsilo/commit/a34e6898b227f62c02faf98f69c2d6dce2d6d2b0))
* **api:** add role to host resource ([7713696](https://github.com/jovulic/zfsilo/commit/7713696e59ab0046cbe3f21eed97d48d17de4f89))
* **api:** convert host role to a tagged union and introduce endpoint ([70b9f04](https://github.com/jovulic/zfsilo/commit/70b9f043a62d439e6c1977aff0b5fedadcfdd332))
* **api:** make server host optional on volume resource ([7f01209](https://github.com/jovulic/zfsilo/commit/7f0120927b9db6d4e93bf4ec5e6ae5588c0feade))
* **app,csi:** disable gocyclo and maintidx ([aa85d99](https://github.com/jovulic/zfsilo/commit/aa85d996a2d9c0c258e55c7aaa0722db66ec7050))
* **app,csi:** fix linting issues ([e3c2483](https://github.com/jovulic/zfsilo/commit/e3c24830644644212424915882559c22bac1c4e5))
* **app:** add host model ([742b0a3](https://github.com/jovulic/zfsilo/commit/742b0a39aad1f620dab473c946310d3e8a840186))
* **app:** add role to host model and rename password to key ([f54964b](https://github.com/jovulic/zfsilo/commit/f54964bd9f749a83f0950d737faf30c92efc4e9e))
* **app:** add sync hosts function to the app ([be1e08c](https://github.com/jovulic/zfsilo/commit/be1e08cd71c602360bdc524d0a149bb03a4249bc))
* **app:** add system config to database and crypto related utils ([092283c](https://github.com/jovulic/zfsilo/commit/092283c09de9f2ae7a2f66c3eee8d788f9b5cc40))
* **app:** better host connection config and add role ([407e391](https://github.com/jovulic/zfsilo/commit/407e391fd05a160a79793db5f8c75484af3de546))
* **app:** change device exist timeout to 30s ([ee4b756](https://github.com/jovulic/zfsilo/commit/ee4b756592365a9698920ff6969c0038234db0c7))
* **app:** create executor factory and wire it ([db68b66](https://github.com/jovulic/zfsilo/commit/db68b66d20d6eaed7d77411aa934e59b83c4f590))
* **app:** create lib package in command and introduce host util ([52647c6](https://github.com/jovulic/zfsilo/commit/52647c6cce7d28baabaaac350e596d82cc141805))
* **app:** fix iscsi and nvmeof command tests ([2381a52](https://github.com/jovulic/zfsilo/commit/2381a52febebc0312e4b1da8ff3e1e4f6105dbdb))
* **app:** fix linting errors ([4311487](https://github.com/jovulic/zfsilo/commit/4311487d5a46b3b5d99b6d85274c5b801f4fa779))
* **app:** implement host role related changes ([b97608b](https://github.com/jovulic/zfsilo/commit/b97608bc4ef98a1bd56ab641964b8961740e61cc))
* **app:** regenerate wire ([3a1dda6](https://github.com/jovulic/zfsilo/commit/3a1dda60385eb58998691aab41f01556d7a731f3))
* **app:** remove command host lib ([f56e693](https://github.com/jovulic/zfsilo/commit/f56e693eb1121db6d939b1da1fb0c70468785da2))
* **app:** remove volume transport enum ([e3393b4](https://github.com/jovulic/zfsilo/commit/e3393b4aac075771a60609fffaafbcc3abc458a5))
* **app:** replace iqn with client id in config and other related updates ([6671a8f](https://github.com/jovulic/zfsilo/commit/6671a8fbfcdcb942d3034445e563e50cace3654d))
* **app:** specify kb for stats df commands ([fe36acd](https://github.com/jovulic/zfsilo/commit/fe36acd30630648476c677a40e947192cc9d8b78))
* **app:** split ip from port from address in nvmeof connect ([c416a28](https://github.com/jovulic/zfsilo/commit/c416a28398bea94e9eac3e6dddc1227f3075c5a0))
* **app:** update config to build off host ([5dd7472](https://github.com/jovulic/zfsilo/commit/5dd74720552f68b2cd4f79bac86be0c92e532d04))
* **app:** update config.json ([4d0294f](https://github.com/jovulic/zfsilo/commit/4d0294fc849c1361ab438837ce45238c12e7a9f5))
* **app:** update converter to support prop changes and new transport prop ([7e97649](https://github.com/jovulic/zfsilo/commit/7e97649b2393a1b6a81f5284a7de82b6dc0fcf69))
* **app:** update converter with host and volume changes ([b35ef60](https://github.com/jovulic/zfsilo/commit/b35ef608692426f6d30a081be028d3d8768cc3cb))
* **app:** update get capacity to go over all storage hosts ([36316c5](https://github.com/jovulic/zfsilo/commit/36316c5273e2cd614b4405b868d901e6d0afa8f4))
* **app:** update service sync with host and related changes ([de8c959](https://github.com/jovulic/zfsilo/commit/de8c959e63cd6e7ea034ba87a11af7898dda7c03))
* **app:** update to resolve the device path by glob to avoid needing to know the ip exactly ([d20cd8d](https://github.com/jovulic/zfsilo/commit/d20cd8d4b3ca20cafd5db68a38f7d22a71162ebf))
* **app:** update volume model with reference to host and better transport ([9168809](https://github.com/jovulic/zfsilo/commit/91688095006d3a6deb14799392b904dcf6503be5))
* **app:** update volume service to defer volume creation until host is known and other related changes ([4951741](https://github.com/jovulic/zfsilo/commit/4951741647dedac9add2a8bb36c3301ce6b80914))
* **app:** wire host and cryto init ([f729bab](https://github.com/jovulic/zfsilo/commit/f729bab73af490b6a7caf667a86ee1f57a925796))
* **app:** wire in host service ([2b210f1](https://github.com/jovulic/zfsilo/commit/2b210f11a41cf386ec60e65404c91fc1b590a96f))
* **csi:** add env full for host and fix other wiring ([c32175d](https://github.com/jovulic/zfsilo/commit/c32175d5c314b60b47ff3a74ac89c7bdbef67e20))
* **csi:** replace loop with contains ([f8d00a5](https://github.com/jovulic/zfsilo/commit/f8d00a59eba194de29381613206bf36ac512ab77))
* **csi:** simplify and organize csi config ([25bd9a6](https://github.com/jovulic/zfsilo/commit/25bd9a62057df433a19d5eac4634a472e5ff4600))
* **csi:** simplify csi given app changes and better error mapping ([7ddd206](https://github.com/jovulic/zfsilo/commit/7ddd206df1a12d8903f77ac90bc4e83c3f79772a))
* **csi:** tidy up service tests a bit ([0832ff4](https://github.com/jovulic/zfsilo/commit/0832ff489fedaee1a31ec3518dfa7bd6b61f71f2))
* **csi:** trying to fix csi tests when testing different transports ([667987f](https://github.com/jovulic/zfsilo/commit/667987f3f53f962d8c28ec8ae94d4e09f47e672d))
* **csi:** update csai given id and api changes ([91d51e5](https://github.com/jovulic/zfsilo/commit/91d51e58d34ba4848c82fc344f5fdbd7aed4b1ac))
* **csi:** update csi config ([7626e54](https://github.com/jovulic/zfsilo/commit/7626e546b67cd558b4f6dcb1257646b426afb68f))
* **lib:** add mock executor to command library ([9ff7560](https://github.com/jovulic/zfsilo/commit/9ff75607170f25074f8953037a6747f887236409))
* lowercase check job name ([a37caa0](https://github.com/jovulic/zfsilo/commit/a37caa0093b388682adbbb2b74fccf28016aa1fd))
* **nix:** configure give and take with nvme-of setup ([00fc9e4](https://github.com/jovulic/zfsilo/commit/00fc9e43ed76d739a99ac7bdb7f75f80841e91db))
* **nix:** move kernel modules to initrd to fix their loading in microvm ([43c42ec](https://github.com/jovulic/zfsilo/commit/43c42ec5491c1d73ba098b79203c2c08db883078))
* rename flake variables with dashes ([ac9018b](https://github.com/jovulic/zfsilo/commit/ac9018b40527eea2d009f97a724707313eae9e78))
* **srv:** use 127.0.0.1 rather than localhost ([990b02f](https://github.com/jovulic/zfsilo/commit/990b02f047097299d8b7e2497acd946ceddf9715))
* update AGENTS.md ([0cbb470](https://github.com/jovulic/zfsilo/commit/0cbb470c0d1d70efb6fad35465803e9611ee7aa9))

## [0.3.1](https://github.com/jovulic/zfsilo/compare/v0.3.0...v0.3.1) (2026-03-05)


### Bug Fixes

* **app:** fix lint error related to private method placement in file ([ddad517](https://github.com/jovulic/zfsilo/commit/ddad51719545a9514769323f66f0f67c3dd76d6d))


### General Changes

* **app:** add retry to zfs commands to handle busy ([562135d](https://github.com/jovulic/zfsilo/commit/562135dacaf3d43484bfae3d1078b53117582a26))

## [0.3.0](https://github.com/jovulic/zfsilo/compare/v0.2.2...v0.3.0) (2026-03-04)


### Features

* **app:** separate setup from auth in iscsi publish and apply auth during connect ([a7defd6](https://github.com/jovulic/zfsilo/commit/a7defd6a86f12ae29d7de54af6b84144edf0580b))


### General Changes

* **nix:** update readiness probe for dev stack ([cd29517](https://github.com/jovulic/zfsilo/commit/cd29517878c6e47c44b58151b0072534678bdbd8))

## [0.2.2](https://github.com/jovulic/zfsilo/compare/v0.2.1...v0.2.2) (2026-03-04)


### Bug Fixes

* **app:** cast secret value to string in uses ([062d224](https://github.com/jovulic/zfsilo/commit/062d2243a52324f31a11dd99422a926eea1d310b))
* **app:** type sensitive config values as secret ([92d1f95](https://github.com/jovulic/zfsilo/commit/92d1f950b1a296441d29073750a3bd4750b5c377))

## [0.2.1](https://github.com/jovulic/zfsilo/compare/v0.2.0...v0.2.1) (2026-02-17)


### Bug Fixes

* disable nix sandbox in workflow ([c0dcbfa](https://github.com/jovulic/zfsilo/commit/c0dcbfaf8967da3172d25803c1d8d30778e04620))

## [0.2.0](https://github.com/jovulic/zfsilo/compare/v0.1.0...v0.2.0) (2026-02-17)


### Features

* **...:** add template to expose the microvm runner as package ([a3f3668](https://github.com/jovulic/zfsilo/commit/a3f3668eb16979d5cebaae76d9471d1eeb48dbb5))
* **...:** create template nix flake and copy over waypoint machine for template ([ff487d5](https://github.com/jovulic/zfsilo/commit/ff487d50e74e78d1e0161071abc958725eda2d06))
* **api,app:** introduce volume status ([fc5ddb3](https://github.com/jovulic/zfsilo/commit/fc5ddb3151cd73346b05e21f5c50c4c540578879))
* **api,app:** simple greeter service with wire and working build with go workspaces ([021568a](https://github.com/jovulic/zfsilo/commit/021568a535ecef807792d0f9e541990ef4c002f1))
* **api:** add openapi embed ([95b0616](https://github.com/jovulic/zfsilo/commit/95b061676b608cc301cb95b544d399066d5aa6c5))
* **api:** add remaining volume commands ([5fdb051](https://github.com/jovulic/zfsilo/commit/5fdb0514b6a7f92d371278ec3423b8ba09e9692d))
* **api:** add root and volume service proto spec ([78879c1](https://github.com/jovulic/zfsilo/commit/78879c15adf6b9f90dffe0a4319f0d9a87898d95))
* **api:** embed gnostic within api source ([4dd871a](https://github.com/jovulic/zfsilo/commit/4dd871acc06ae5ff111b949e1651a8053a1fc610))
* **api:** setup api repository with simple proto service built via buf ([8bc74b8](https://github.com/jovulic/zfsilo/commit/8bc74b80599a6ab1b8cdb193177854a0de07d71c))
* **api:** setup protoc-gen-connect-openapi ([67e876a](https://github.com/jovulic/zfsilo/commit/67e876aacb1a2aa7c7d32b97b61faf8622e5c040))
* **api:** setup protoc-gen-go-aip ([f35d488](https://github.com/jovulic/zfsilo/commit/f35d4886fa55926f68e20c64be92cb5b63f5bb73))
* **api:** setup protovalidate ([a722174](https://github.com/jovulic/zfsilo/commit/a722174dd25e508f3d5bc08b50744fb434c9a69c))
* **app,csi:** add test short variant ([084ff1b](https://github.com/jovulic/zfsilo/commit/084ff1b42257db216f63a206624172b8c20c4592))
* **app,csi:** create and wire in container images ([6bd0aa9](https://github.com/jovulic/zfsilo/commit/6bd0aa995dbda3dc6f3db74b2f5ae4ce71ad41e7))
* **app,csi:** improve log interceptor to log errors ([5ae4993](https://github.com/jovulic/zfsilo/commit/5ae499346511582c8a4f1d16b7e7f93be7e80e19))
* **app,nix:** init app and wire it in ([fdd7883](https://github.com/jovulic/zfsilo/commit/fdd78836389e296aea1af080cb05f6186e725f45))
* **app:** add authnz interceptor ([5e745ae](https://github.com/jovulic/zfsilo/commit/5e745aeb59b98e2145cb1fb30fa4838e3c8dc96f))
* **app:** add command.Executor to wire ([6d8618d](https://github.com/jovulic/zfsilo/commit/6d8618d6fd7e4dc7ad25860bf6009ca27d7e2018))
* **app:** add commandline, config, and logging ([aefb9b9](https://github.com/jovulic/zfsilo/commit/aefb9b997e14aaa0deef787b57847d729a98c23e))
* **app:** add literal command package ([0664ac9](https://github.com/jovulic/zfsilo/commit/0664ac9388feeee29f8dce86c5ea4c06525949f7))
* **app:** add log interceptor ([a5dc15e](https://github.com/jovulic/zfsilo/commit/a5dc15eda6cd783a7f09da58f36318cb3b21661a))
* **app:** add openapi route ([bb60b1d](https://github.com/jovulic/zfsilo/commit/bb60b1d455fb0464531ad4d5fe99f31f37485a9e))
* **app:** add self signed certificate to server ([9b3041f](https://github.com/jovulic/zfsilo/commit/9b3041fbb599e9a57733e6fc73f1a7bc5c6d731d))
* **app:** add set property command to zfs ([51c290a](https://github.com/jovulic/zfsilo/commit/51c290adfd4e2621f623b4e9a09289d0b640aaf7))
* **app:** add slogctx and use it in main ([174cd50](https://github.com/jovulic/zfsilo/commit/174cd50a1903b2509d05d14e6e5f9e1f33f2c6cb))
* **app:** add validate interceptor ([f958b03](https://github.com/jovulic/zfsilo/commit/f958b03463efafaf1009a471e5df4fc238026ae8))
* **app:** configure slog into gorm logger ([cb403e4](https://github.com/jovulic/zfsilo/commit/cb403e4b9d8e9930dfcb0da992187ce4e5c840a4))
* **app:** create iscsi command package ([975867c](https://github.com/jovulic/zfsilo/commit/975867c3dbf3628cdb4d6840bad92e18d3df7956))
* **app:** create mkfs command package ([a9a0280](https://github.com/jovulic/zfsilo/commit/a9a0280ea969ef11207390c15d50511fb31846d2))
* **app:** create mount command package ([2c48608](https://github.com/jovulic/zfsilo/commit/2c486086ab149757dbeb982e94f0c2118d2aecfe))
* **app:** create zfs command with create, destroy, and an exist method ([066335c](https://github.com/jovulic/zfsilo/commit/066335c6e7ad5a9da8f6352688556c8cc5876181))
* **app:** implement get capacity route ([d7603b6](https://github.com/jovulic/zfsilo/commit/d7603b61af393e3481c4dd11ab658e5c4d4b66f9))
* **app:** implement list volumes ([4d9157a](https://github.com/jovulic/zfsilo/commit/4d9157a2742705d86bbf63c99564b6235fa61ebf))
* **app:** implement mount volume ([a87ea5d](https://github.com/jovulic/zfsilo/commit/a87ea5dd81a963626c2fa847fb0149f655d09412))
* **app:** implement sync volume(s) methods ([605a439](https://github.com/jovulic/zfsilo/commit/605a43911f675c73533e471b95ed885b8123c5af))
* **app:** implement the volume create method ([b11fe16](https://github.com/jovulic/zfsilo/commit/b11fe162ecf7fa2d95532c01cbbd248870234d0f))
* **app:** implement unmount volume ([1c661b8](https://github.com/jovulic/zfsilo/commit/1c661b8f64288e49e9cf78caa0972da7546ac9ae))
* **app:** implement volume connect ([0e5620d](https://github.com/jovulic/zfsilo/commit/0e5620d1384cd35733f8b92cf24a2b04af86eaca))
* **app:** implement volume delete ([a28ea5a](https://github.com/jovulic/zfsilo/commit/a28ea5ad87324e5511b31f399d86aef8237736be))
* **app:** implement volume disconnect ([8577a47](https://github.com/jovulic/zfsilo/commit/8577a47b66840fe37d15d7e07cfcc73849f38845))
* **app:** implement volume get method ([add7226](https://github.com/jovulic/zfsilo/commit/add7226a4d5168087b02359dba48aa6054d0cf0b))
* **app:** implement volume publish route ([2528c0f](https://github.com/jovulic/zfsilo/commit/2528c0fcb55cdeb48f8f8d1aaccec8342fe29fee))
* **app:** implement volume stats ([b8e53e4](https://github.com/jovulic/zfsilo/commit/b8e53e453ffc8f8e180b900052797f6aaeadf534))
* **app:** implement volume unpublish ([e813e4a](https://github.com/jovulic/zfsilo/commit/e813e4a6432b8dd18932d4015050956612ac1e4b))
* **app:** implement volume update ([13eaa6f](https://github.com/jovulic/zfsilo/commit/13eaa6f85a186f89b5958ae63a6f0b59d2678d24))
* **app:** improve service methods with try package and address todos ([a39d6b8](https://github.com/jovulic/zfsilo/commit/a39d6b88f6f7e41a707bebd1569ea7fa3147386b))
* **app:** make service errors responses more descriptive ([18d8422](https://github.com/jovulic/zfsilo/commit/18d8422007dd114857cb549426b46c0a66812c4a))
* **app:** rename mkfs to fs and add resize command ([05f5ad9](https://github.com/jovulic/zfsilo/commit/05f5ad9bef88121e18c6584717732fc547a4ea52))
* **app:** setup golangci-lint ([c82b324](https://github.com/jovulic/zfsilo/commit/c82b324e81ddabe500c37808b0673c2a0e605cd3))
* **app:** setup goverter and a volume api-db mapping ([f57a0b1](https://github.com/jovulic/zfsilo/commit/f57a0b16c965664fc4f7b3052b29f149f1e73ea8))
* **app:** setup graterm for graceful shutdown ([2b74a8e](https://github.com/jovulic/zfsilo/commit/2b74a8e2826ebb764b90d271d8f52c4e627d21be))
* **app:** setup grpchealth ([3f34a87](https://github.com/jovulic/zfsilo/commit/3f34a87e64f7cb63ae8272a87e24e79cc3e5ba74))
* **app:** setup grpcreflect ([b0ef176](https://github.com/jovulic/zfsilo/commit/b0ef17684422e2c46efd8ccd78102069ccfc08a7))
* **app:** setup grpcui ([0adc261](https://github.com/jovulic/zfsilo/commit/0adc26192c12fb632d76647a77e95ef7c5b8c3d8))
* **app:** setup root service and volume service types ([c80c96b](https://github.com/jovulic/zfsilo/commit/c80c96bf6496f8a8db90612f6b627dce66c56e1f))
* **app:** setup sqlite and create volume schema with tests ([709a4f6](https://github.com/jovulic/zfsilo/commit/709a4f689cbf6cd25dde3f024cd52b4324960633))
* **app:** support updating volume options ([40aa4f6](https://github.com/jovulic/zfsilo/commit/40aa4f6c71e083102fd9446287448b09acf07e77))
* **app:** update create and delete service methods with transactions and zfs command usage ([40e5223](https://github.com/jovulic/zfsilo/commit/40e5223607252a9e3c1497061a48e7ac369a03d8))
* **app:** wire in log authnz and validate interceptors ([22a848e](https://github.com/jovulic/zfsilo/commit/22a848e10cefda42b4d24c1fcaca3f5808ce32c1))
* **csi:** add validation or just complete the rest of the csi methods ([a149201](https://github.com/jovulic/zfsilo/commit/a149201e923ea9b751996707687145ca9efc33d0))
* **csi:** implement controller expand volume ([35b5b95](https://github.com/jovulic/zfsilo/commit/35b5b95ce2d70f45407ddb2ffff6d76b1e293b68))
* **csi:** implement controller get volume ([28548d9](https://github.com/jovulic/zfsilo/commit/28548d94f15a776adae11b30baeeea099e0d360c))
* **csi:** implement controller modify volume ([7970a7d](https://github.com/jovulic/zfsilo/commit/7970a7d6c38cd196b69e81452b82aeb905cb0ebe))
* **csi:** implement controller publish volume ([8518850](https://github.com/jovulic/zfsilo/commit/85188506d9c9a27fe5d1a92a2ed4cdd41ba9d20d))
* **csi:** implement controller unpublish volume ([5703ab5](https://github.com/jovulic/zfsilo/commit/5703ab57caee92790a303b1275908cdefcc3a9f0))
* **csi:** implement create volume ([00aeb7e](https://github.com/jovulic/zfsilo/commit/00aeb7eaadd71b12ffe1d34dd57cdbc2224f3267))
* **csi:** implement delete volume ([1cda07d](https://github.com/jovulic/zfsilo/commit/1cda07dcf50ac5e6d20a916c6b822bea1d4a9ea0))
* **csi:** implement get capacity ([39724ab](https://github.com/jovulic/zfsilo/commit/39724abe128eac65e71f707bcc9585b15cc9fdd2))
* **csi:** implement list volumes ([50d0ff4](https://github.com/jovulic/zfsilo/commit/50d0ff4f49be551300792c57192eb3b4c059a0bc))
* **csi:** implement node expand volume ([7e06b8f](https://github.com/jovulic/zfsilo/commit/7e06b8f5518ba6c49ceeca5eb832c1c4bff9a74c))
* **csi:** implement node get volume stats ([a5d659e](https://github.com/jovulic/zfsilo/commit/a5d659ea7ab6bf2bda8f54ebca256403e2048e8b))
* **csi:** implement node publish volume ([9ee0a67](https://github.com/jovulic/zfsilo/commit/9ee0a67c760f49928f755ba2235e4af4007b801b))
* **csi:** implement node unpublish volume ([6e98ea1](https://github.com/jovulic/zfsilo/commit/6e98ea149ea399048ce2f5ab2d77e3b29cb9ddfc))
* **csi:** implement validate volume capabilities ([ff68661](https://github.com/jovulic/zfsilo/commit/ff686610d01225db3cad53626ab4a06d71175bef))
* **csi:** introduce csi sanity testing ([81f6c0e](https://github.com/jovulic/zfsilo/commit/81f6c0e27187f064f150de5eb82bf90c71e73add))
* **csi:** introduce error helpers ([62d8bfd](https://github.com/jovulic/zfsilo/commit/62d8bfde2679f99f0613b2e5d19860bac2d00886))
* **go:** setup workspace and link lib to app ([8fffb59](https://github.com/jovulic/zfsilo/commit/8fffb594c71417b9c0638aa8b94b97c0a112fe07))
* **lib:** add genericutil package ([e021742](https://github.com/jovulic/zfsilo/commit/e0217427cf7bdfba05906993889b259fadcf9677))
* **lib:** add objects package to hold useful functions on objects ([0c2e32e](https://github.com/jovulic/zfsilo/commit/0c2e32ec10e350107eec7977e0dd0cd30880f3b7))
* **lib:** add selfcert package ([0ce255f](https://github.com/jovulic/zfsilo/commit/0ce255f670ec60492859bed5e775adb9edcb9f0d))
* **lib:** add stringutil package ([b195526](https://github.com/jovulic/zfsilo/commit/b195526360316566b94a39b01414d5e2ea18ba99))
* **lib:** create command package ([8bf6e77](https://github.com/jovulic/zfsilo/commit/8bf6e77886fe4c38c51b741b3dd86b17c58957be))
* **lib:** create tagged library ([030d439](https://github.com/jovulic/zfsilo/commit/030d4393b95370cbdcf97bab8923d3d4321e8ebe))
* **lib:** create try package to help with do/undo ([dc6cf6f](https://github.com/jovulic/zfsilo/commit/dc6cf6f3021bac7d87041b3328891600631d97f8))
* **nix,app,csi:** csi setup and impl of csi identity server ([301f988](https://github.com/jovulic/zfsilo/commit/301f988f8b843590f5a02197643bd9656252e4e7))
* **nix,app:** add just and configure in app ([8eb1f2f](https://github.com/jovulic/zfsilo/commit/8eb1f2f3241e395fe543324fdf0715227506da9a))
* **nix,dev:** replace dev scripts with process-compose-flake and services-flake ([c7cf82e](https://github.com/jovulic/zfsilo/commit/c7cf82eaf1dd967e7b26002f77833acd10db2563))
* **nix,dev:** setup root flake and dev vms ([ee39e15](https://github.com/jovulic/zfsilo/commit/ee39e15c322aeb24aa3bf1c589a92414ac3df3d9))
* **nix:** replace eachSystem with flake-parts ([c2ac8ae](https://github.com/jovulic/zfsilo/commit/c2ac8ae240be0a5d335d3d59e22902db83a1c327))
* **nix:** update nixpkgs to 25.05 ([2d85396](https://github.com/jovulic/zfsilo/commit/2d85396ece86d4212d7fed6dc0023cdfdf5f2720))
* **root:** add AGENTS.md ([f6fd821](https://github.com/jovulic/zfsilo/commit/f6fd8215ee44d2c08af0fe516ae617e4d0989a07))
* **root:** add justfile to root and an infra command to standup dev infrastructure ([a7f0658](https://github.com/jovulic/zfsilo/commit/a7f065808ce61d441cef4b9a3f445139c898ee71))
* setup release please and artifact publish ([dd149e4](https://github.com/jovulic/zfsilo/commit/dd149e40bbbf5e89a218d3836d5b425345837728))
* update to nixos-25.11 ([fba9b54](https://github.com/jovulic/zfsilo/commit/fba9b54760c55c40c5f98b6ef660414ebaffdd0d))


### Bug Fixes

* **api:** create gen folder if it does not exist ([ce74826](https://github.com/jovulic/zfsilo/commit/ce7482610934971f9a3ba6790dc0d1d15447d717))
* **api:** fix go import path in gen and do not modify gnostic path ([8bc3b26](https://github.com/jovulic/zfsilo/commit/8bc3b2642cff14c900e60711b3970772525e5887))
* **api:** use correct regex for volume id ([a34bdcf](https://github.com/jovulic/zfsilo/commit/a34bdcff5d76728e6e741c862fc8cac264cdb680))
* **api:** volume sparse to optional to allow for false ([e079f8f](https://github.com/jovulic/zfsilo/commit/e079f8fce48563145ce98d238d0718f70b0083b2))
* **app:** check for constraint error on volume create ([4359230](https://github.com/jovulic/zfsilo/commit/43592300cc04fa0d9e3cd7872ae06089f2d9a3c0))
* **app:** do not clear initiator iqn before using it ([6cc3fe8](https://github.com/jovulic/zfsilo/commit/6cc3fe8a56ac99dd492307a5a3e9efbe671c1f23))
* **app:** ensure iqn has valid characters ([9e229e9](https://github.com/jovulic/zfsilo/commit/9e229e9825f50fe1dcc0cfee8ff7bdb2eb884abc))
* **app:** fix default values in config ([d0e300b](https://github.com/jovulic/zfsilo/commit/d0e300beb2de4a00f1d17a88604a2c40445fc665))
* **app:** fix zfs test on set property ([6e2f494](https://github.com/jovulic/zfsilo/commit/6e2f49475e951c67b2d8dc2897edd1ada53b25f8))
* **app:** handle zero times in timestamp conversion ([df65917](https://github.com/jovulic/zfsilo/commit/df65917277fcbfbeb93b082a3c694c82d0e971d8))
* **app:** log mode text should map to text ([75f5717](https://github.com/jovulic/zfsilo/commit/75f5717453e61249ee39aaa8407e6be9b95bf26a))
* **app:** make change from golangci-lint ([6305a53](https://github.com/jovulic/zfsilo/commit/6305a538652ca2d456c70ab64074829e1289cd10))
* **app:** trim whitespace around bearer token ([ff86725](https://github.com/jovulic/zfsilo/commit/ff86725313323315c1def6c7c1425bb516502f55))
* **app:** update local config.json ([75c0748](https://github.com/jovulic/zfsilo/commit/75c07481d2a01b39f70d99ab61bc9519a5c4b44f))
* **app:** update nix derivation ([a000656](https://github.com/jovulic/zfsilo/commit/a000656b07419991ceb7e706d80996b360556296))
* **app:** use errors.As to specifically pull the field error type ([488a076](https://github.com/jovulic/zfsilo/commit/488a0764d7ec5b03a1d47404a51e5ce92372cb08))
* **app:** use tls when connecting to server address to avoid noisy log ([6e8565d](https://github.com/jovulic/zfsilo/commit/6e8565d7d2a40ecaa7a8b63ad9e6e37c13427111))
* **app:** use transaction inside a transaction ([0283ceb](https://github.com/jovulic/zfsilo/commit/0283cebb6de08771d272aff53838afb51bf5929b))
* **csi:** add port to target portal ([4c0f9cb](https://github.com/jovulic/zfsilo/commit/4c0f9cbd39c01a4771d2aa49ba3e55143dd03db5))
* **csi:** fix some sanity errors ([541b5c6](https://github.com/jovulic/zfsilo/commit/541b5c6a706b8ef46c13d624e005bcf26a10b418))
* **csi:** fix validating volume path ([d6760a0](https://github.com/jovulic/zfsilo/commit/d6760a0d7574629b3cfc7a3cf496fc9eec88542f))
* **csi:** more csi sanity test related fixes ([b6b5294](https://github.com/jovulic/zfsilo/commit/b6b5294ab9eb8ea8821d959bf9f271dec4efeac4))
* **csi:** more fixes for the csi sanity tests ([8f3b31d](https://github.com/jovulic/zfsilo/commit/8f3b31d9917612aa4abeff17e6ea1ebc36048e0d))
* **dev:** fix justfile start command ([e4b23d8](https://github.com/jovulic/zfsilo/commit/e4b23d80e4cdb7352b782905c8ade722739b6213))
* fix csi image apps ([91a9cc1](https://github.com/jovulic/zfsilo/commit/91a9cc11bd63465d36493b656c205718b96c1c6b))
* **lib:** command.Executor Exec method should return a pointer result ([3c0f5dc](https://github.com/jovulic/zfsilo/commit/3c0f5dc63dd0e4ea63b167ea1328a606590c8b75))
* **lib:** correct local executor spelling ([6bb814d](https://github.com/jovulic/zfsilo/commit/6bb814d18a61d44025224bd6dd3ec9b6a725b8c4))
* **lib:** fix tagged tests ([e9eb6db](https://github.com/jovulic/zfsilo/commit/e9eb6db39915ddfa1094a70cccd55cc89fd17d9e))
* **lib:** shadow is not a linter name in golangci ([e8c1c62](https://github.com/jovulic/zfsilo/commit/e8c1c6223489b4a7a8bced8c26db6426820b21d6))
* **nix:** allow adding arguments to nix run app ([2def3c0](https://github.com/jovulic/zfsilo/commit/2def3c051a68a44d1cedc6527b0783b087370ced))


### Documentation

* **app:** add comments around gorm slog adapter logging ([2670c58](https://github.com/jovulic/zfsilo/commit/2670c581ec226a289c6a94d5c839097dd0188540))
* **app:** add package doc to config ([d6abc5b](https://github.com/jovulic/zfsilo/commit/d6abc5bc3e3bfdac5155ae13bffe8609b59287cf))
* **app:** file inline comment format ([959b7b0](https://github.com/jovulic/zfsilo/commit/959b7b09a849cbdf37c9400b2098c3a8f3827d2e))
* **app:** remove extra comment ([c803092](https://github.com/jovulic/zfsilo/commit/c803092210f0b279b0584b5265662cb0f14ed9cf))
* **app:** tidy up comments around database volume types ([c8bc825](https://github.com/jovulic/zfsilo/commit/c8bc825d21a378b3afa4df17d62f29929b5d3ffd))
* **csi:** add comment around how options are configured via parameters ([04516e2](https://github.com/jovulic/zfsilo/commit/04516e28cb6b7760f16e3088f5b3ace04293408c))
* **csi:** fix csi service comment ([dbf8ebb](https://github.com/jovulic/zfsilo/commit/dbf8ebbad2d7b1e21ac982d56bad8ea625c537e3))


### Styles

* **csi:** minior tweaks to make things more readable ([b156abc](https://github.com/jovulic/zfsilo/commit/b156abc29e10964d1e7064ba242968ac9a2ab42b))


### Code Refactoring

* **api:** change protoc plugins to get resolved locally ([c025d3d](https://github.com/jovulic/zfsilo/commit/c025d3da4c9a2dad48b20f7220e75433b2a37353))
* **app:** convert command to a flow pattern of usage ([2392471](https://github.com/jovulic/zfsilo/commit/23924712064ab4589cea237aaead6ff500aa2ee4))
* **app:** use capitcal case for tagged unions ([7fa1042](https://github.com/jovulic/zfsilo/commit/7fa10420f293ff15b0cb01eb409813e5c27159f6))
* **csi:** actually should be using connect to connect to zfsilo ([929cf75](https://github.com/jovulic/zfsilo/commit/929cf75d73c1a4c8561a7eeee1c6ed936d63844a))
* **csi:** move csi service mapping function to their own file ([6bb56bf](https://github.com/jovulic/zfsilo/commit/6bb56bfb9de0ff5dc651aaa2b469d6de4f7f82b0))
* **csi:** rename store to zfsilo ([c1f3257](https://github.com/jovulic/zfsilo/commit/c1f3257ab9e360fd7dd8d6d48fda51ae388af73b))
* **dev:** move dev start script to dev folder and top-level justfile for ease ([4bf5ca6](https://github.com/jovulic/zfsilo/commit/4bf5ca6e37e4029cde15e90c0b24a2d12887e316))
* **lib:** rename structs to structutil package and add tests ([6afc6ed](https://github.com/jovulic/zfsilo/commit/6afc6eda06f7b31a733309d67c79dec4b27fae5f))
* **lib:** update tagged tests to operate from test scope ([3e03f98](https://github.com/jovulic/zfsilo/commit/3e03f985562f101d48ce43c180cb6829a5dcc35a))
* **lib:** use structutil ([81dfb88](https://github.com/jovulic/zfsilo/commit/81dfb88a13d892678af15445c9ceeb4cf264b6ce))
* **nix,app:** expose shell packages in addition to derivation ([54eeddc](https://github.com/jovulic/zfsilo/commit/54eeddc35e533aa114246ab080db83c84b86fe79))
* **root,app:** rename just infra to just dev ([a19fb86](https://github.com/jovulic/zfsilo/commit/a19fb86b2b6cf402a2bed8383b2582deefd9fff6))


### General Changes

* add build command to root justfile ([f946e54](https://github.com/jovulic/zfsilo/commit/f946e54a929df5379a2d895bc915a959015fa0ed))
* add golangci step to check and convert into matrix run ([302f56b](https://github.com/jovulic/zfsilo/commit/302f56b72418dc567645646903428b036c7099d8))
* add lint to root justfile ([cf162c1](https://github.com/jovulic/zfsilo/commit/cf162c17227a5603cd7fa93e7db28356c8c79199))
* **api:** add create method to volume service ([ab1e4e4](https://github.com/jovulic/zfsilo/commit/ab1e4e471fad1595a253a739c8d76451506e7f01))
* **api:** add justfile and build command ([96a25da](https://github.com/jovulic/zfsilo/commit/96a25dacff1bbbf1e81ef36685a70b990687b01b))
* **api:** add name consistency check (between name and id) to volume message ([85a0d86](https://github.com/jovulic/zfsilo/commit/85a0d86bc4a0d3ae0f988383ef11854bcb203851))
* **api:** commit generated source ([4c48f50](https://github.com/jovulic/zfsilo/commit/4c48f5047ec651af7207e110654b8faf78cccc32))
* **api:** commit generated source ([088b108](https://github.com/jovulic/zfsilo/commit/088b108cf1407ade884986fabb41def2a964a028))
* **api:** remove protoc-gen-go-aip ([ff0f7e4](https://github.com/jovulic/zfsilo/commit/ff0f7e40d40309e802e3d5651339c430b932cd70))
* **api:** remove total size from the list volumes response ([37616a6](https://github.com/jovulic/zfsilo/commit/37616a6ac9440e4af0806f7a042d2aec5b4f12e0))
* **api:** rename mount target path to mount path ([1f285db](https://github.com/jovulic/zfsilo/commit/1f285db7d469401945bf3f2ae226a83081d1cada))
* **api:** reorder stats fields ([3bb9b2c](https://github.com/jovulic/zfsilo/commit/3bb9b2cc5813dd4b10dc626efee639b310475e82))
* **api:** update openapi description to not include CSI ([90aca40](https://github.com/jovulic/zfsilo/commit/90aca40561969e1ddf7b7cb32d71a11a22c8b412))
* **app,csi:** add test short just command ([bdf730e](https://github.com/jovulic/zfsilo/commit/bdf730e7545a1d4efe6d8a154f2ff8496e95cec8))
* **app,csi:** setup lint and address errors ([4728f98](https://github.com/jovulic/zfsilo/commit/4728f98e33c303c7d6391b0a98a035ed941202d9))
* **app,lib:** add justfile with test command ([cb4e14c](https://github.com/jovulic/zfsilo/commit/cb4e14c785112bea3b9be120c2c3b40565d41a9d))
* **app:** add a wait for device to exist before mounting ([d45e840](https://github.com/jovulic/zfsilo/commit/d45e84052e093af39b829ac163f22f05c6e6a042))
* **app:** add dataset is busy error handling ([7991007](https://github.com/jovulic/zfsilo/commit/7991007a8316a1e6ec849f592db8aee57cb7d8a5))
* **app:** add fs type to mount arguments ([60a13d3](https://github.com/jovulic/zfsilo/commit/60a13d359cc113c064dd511050e5f9e4fb0362b8))
* **app:** add keys config to service block ([966f28b](https://github.com/jovulic/zfsilo/commit/966f28b6ff21cea22ffffc71098ff351e9e89d9d))
* **app:** add oklog/ulid and run tidy ([c757769](https://github.com/jovulic/zfsilo/commit/c7577698e7cea92e93903d6151f0144ae0299d9d))
* **app:** add placeholder method for create ([590e4d2](https://github.com/jovulic/zfsilo/commit/590e4d2567201bc50ea9230e423a0c50058a9258))
* **app:** add resource name parser util function ([b6cd9cc](https://github.com/jovulic/zfsilo/commit/b6cd9cc3fa42750a86b058778b4a96abb7d31cc6))
* **app:** add samber/lo package ([1acef48](https://github.com/jovulic/zfsilo/commit/1acef480e9abf4f3cb104efac5cdfbea613ea0f5))
* **app:** add stubs for other zfsilo routes ([fef1f40](https://github.com/jovulic/zfsilo/commit/fef1f40951a7458f86b59bc13a929ad6c3ace40a))
* **app:** add utility functions to volume ([e6865bd](https://github.com/jovulic/zfsilo/commit/e6865bd80891262e39b273c8431f6d7e4b599ce7))
* **app:** also add fs type to sync when calling mount ([8ff5633](https://github.com/jovulic/zfsilo/commit/8ff56336c838069d3e394e3e17549d41573c992d))
* **app:** check all volume states in stateful transition routes ([5778840](https://github.com/jovulic/zfsilo/commit/5778840dca43d240c6178938bb6501ad3cda1a83))
* **app:** commit missing file changes ([9c5af14](https://github.com/jovulic/zfsilo/commit/9c5af144687e736b09866d7d496fe6482ca7f614))
* **app:** commit the producer consumer changes to config ([3379de0](https://github.com/jovulic/zfsilo/commit/3379de0ae597f95eb9c24131ec727f3cce11d00a))
* **app:** correct error message words ([7a1def5](https://github.com/jovulic/zfsilo/commit/7a1def5b4df0f6667aed063bdc310a5051354e11))
* **app:** disable funlen linter ([4843e60](https://github.com/jovulic/zfsilo/commit/4843e603cb6449d00115e082653b90838c13d6ec))
* **app:** disable prealloc linter ([6692883](https://github.com/jovulic/zfsilo/commit/6692883e9a44cf837d6b6fac4705004098cca993))
* **app:** fix id initialism ([ef1ce88](https://github.com/jovulic/zfsilo/commit/ef1ce881fe4e18c44aea9ee48f43c54a8c86b29b))
* **app:** fix typo ([871dd5f](https://github.com/jovulic/zfsilo/commit/871dd5f248f0702c14429701c387a4c7f48465c7))
* **app:** fixup zfs package comments and usage pattern ([efc2697](https://github.com/jovulic/zfsilo/commit/efc26973b1280c698c8939e3963d125617365135))
* **app:** generate converter impl ([a1c9d3d](https://github.com/jovulic/zfsilo/commit/a1c9d3db3e4ff71b0c105593feb76bacfbaed9c6))
* **app:** go mod tidy ([4243d1a](https://github.com/jovulic/zfsilo/commit/4243d1aff29428d9489dae77c1fbe210f53e4c3a))
* **app:** introduce producer and list of consumers in command ([ae8bb6a](https://github.com/jovulic/zfsilo/commit/ae8bb6a5f425fa282489aea2db178c89a43aafe6))
* **app:** move greeter service definition ([9eb9728](https://github.com/jovulic/zfsilo/commit/9eb9728fd0d7210a9942ccfed9110dc620f33e28))
* **app:** remove build time main variable ([f7cd72b](https://github.com/jovulic/zfsilo/commit/f7cd72b4f71217c9b1aac53a6ac3ab60bfd0ba7c))
* **app:** remove greeter service ([c47a41e](https://github.com/jovulic/zfsilo/commit/c47a41ed9735d6cabb5d1b5b90b4ffda331e73b7))
* **app:** remove log from within transaction scope ([44676cf](https://github.com/jovulic/zfsilo/commit/44676cf878023d523888bcf4c430474194fd63ae))
* **app:** remove protovalite within greeter as it is handled in interceptor ([a56f420](https://github.com/jovulic/zfsilo/commit/a56f4208142ea71be14e07b717d543a44f9edd0a))
* **app:** remove sourceRoot comment section ([25eb9a2](https://github.com/jovulic/zfsilo/commit/25eb9a28aac3005c4d3db934c5250b0f80408a5d))
* **app:** remove unnecessary nix package filter condition ([8789147](https://github.com/jovulic/zfsilo/commit/8789147e73a3dc940dfbe9878f74e688b0ae56a7))
* **app:** rename packs to keys ([5f8ecac](https://github.com/jovulic/zfsilo/commit/5f8ecac1fa7450dd60a9a04030bd8cfe5fb0eaf6))
* **app:** rename target endpoint to target address ([f8c3e8e](https://github.com/jovulic/zfsilo/commit/f8c3e8e5acd8c55f56911ef2abfcbdb76346dcf6))
* **app:** rename target endpoint to target address ([82e5d59](https://github.com/jovulic/zfsilo/commit/82e5d59a5a29ec31a183c47b8d9152e82b5c0632))
* **app:** run wire ([2edf6ff](https://github.com/jovulic/zfsilo/commit/2edf6ff303823c305ffa118bea611308b3594603))
* **app:** set main version variable in just run ([6324e47](https://github.com/jovulic/zfsilo/commit/6324e47b44f850d3dc2f83326044245d83f5bd23))
* **app:** small wording changes in error messages ([210edeb](https://github.com/jovulic/zfsilo/commit/210edeb013561d9eeb6b203602288645b7378d3e))
* **app:** specify fs type in mount ([6ae063d](https://github.com/jovulic/zfsilo/commit/6ae063dacc6c9b82d5c095a04d1ba3730e40b0aa))
* **app:** update default port to 8080 ([d4acc4f](https://github.com/jovulic/zfsilo/commit/d4acc4fca727d1dd14559831ce755c406213d95e))
* **app:** update local config to be specific with service addresses ([e14850c](https://github.com/jovulic/zfsilo/commit/e14850c76dea8a36a15733929a3d5d7a40531b1f))
* **app:** update sparse to handle optional bool ([861d148](https://github.com/jovulic/zfsilo/commit/861d14837c79bdce95bc6ef50cf613de6cef995e))
* **app:** use slogctx.Err to add errors to logs ([d705cde](https://github.com/jovulic/zfsilo/commit/d705cde39e050b06b58dd0eabf7328492f2b130d))
* **app:** use typing for gorm and updates rather than save ([0ee043f](https://github.com/jovulic/zfsilo/commit/0ee043fce64e2078965695597d8883b903dd5363))
* **app:** wire up converter package ([03511cc](https://github.com/jovulic/zfsilo/commit/03511ccf61508aeb0bf65c6f1c8155cbd5f07c3b))
* **app:** wire up database package ([66238ce](https://github.com/jovulic/zfsilo/commit/66238ce727daf5dd4ea89a63fc99cf19d0670b0b))
* commit go.work.sum ([a889b25](https://github.com/jovulic/zfsilo/commit/a889b2585b43c2a03cc297664f5bea50fc9be339))
* **csi:** add error handling for dataset is busy ([f260f61](https://github.com/jovulic/zfsilo/commit/f260f610227bd51845fbd9d162091b1a1e6af0a2))
* **csi:** add more strict volume name regex ([15f9dfe](https://github.com/jovulic/zfsilo/commit/15f9dfea2aa6ebc21accc097e65ef93ad11ee224))
* **csi:** add some more validation change some error messages ([8f13cd7](https://github.com/jovulic/zfsilo/commit/8f13cd78db534b3672d021ca875da3443557f832))
* **csi:** check for parent dataset id in parameters ([290110e](https://github.com/jovulic/zfsilo/commit/290110e57df90343d622613a9012e5d18fdd9cd1))
* **csi:** gitignore and golangci ([b8788fa](https://github.com/jovulic/zfsilo/commit/b8788fa09fd3d753701c5939202047ac785157cc))
* **csi:** go mod tidy ([29a3bc2](https://github.com/jovulic/zfsilo/commit/29a3bc255d1a1809f281616497aca1ac7f59dca9))
* **csi:** remove special dataset is busy error handling ([0258cdc](https://github.com/jovulic/zfsilo/commit/0258cdc4f57d9170afb81f2672589100ba100918))
* **csi:** remove unused import ([742c6fc](https://github.com/jovulic/zfsilo/commit/742c6fcb988531add5d2e96fa590136a99c17fea))
* **csi:** update not supported method to return invalid argument ([c344c9e](https://github.com/jovulic/zfsilo/commit/c344c9e51763e31fe8de5f8cac31d9b67ff95880))
* **csi:** use maps.Copy ([a981ec0](https://github.com/jovulic/zfsilo/commit/a981ec07506a87cd34a065c1036ca31c0012afcc))
* **dev:** cleanup logging for start script to make it readable ([9ccb8cd](https://github.com/jovulic/zfsilo/commit/9ccb8cdb1b4716b50442d7178d5a6148f7baad81))
* **lib,app:** update golangci config ([21a7d0d](https://github.com/jovulic/zfsilo/commit/21a7d0d20a77fc4bfac22e6a0f6fdae7d23264b2))
* **lib:** add golangci config ([62958f9](https://github.com/jovulic/zfsilo/commit/62958f9204406dfb22b6b8553b6306d7c40b49ff))
* **lib:** add mod and valid packages ([ca4ccce](https://github.com/jovulic/zfsilo/commit/ca4ccce128805ab89346b63c7e789757f4ea04ce))
* **lib:** add simple lib package file at the top level ([31c89fe](https://github.com/jovulic/zfsilo/commit/31c89fe69b0bf218c8a1ab63a7f79bd70943bd16))
* **lib:** create flow package ([d21248a](https://github.com/jovulic/zfsilo/commit/d21248a2618d07d57da4fd1ff993d92a3eadb3cc))
* **lib:** delete flow package moving apply over to genericutil ([0ed51ac](https://github.com/jovulic/zfsilo/commit/0ed51aca869fa69b28ae2c89f68a604f8c9fa2ed))
* **lib:** go mod tidy ([042e908](https://github.com/jovulic/zfsilo/commit/042e9082d20b4b72406c69eb9d06a3697e9af199))
* **lib:** password to be option to allow for passwordless login ([ad070d5](https://github.com/jovulic/zfsilo/commit/ad070d5d4a78dc3a9247d655bf2130f12c39b2f3))
* **lib:** rename objects packages to structs ([7973ca3](https://github.com/jovulic/zfsilo/commit/7973ca326bcc19e30183d520981182c864ce94af))
* **nix:** add toybox (for nc) and openssh (for ssh) as used in infra command ([9766b5d](https://github.com/jovulic/zfsilo/commit/9766b5dfe830d837dd3ea16ccf94109d86373b83))
* **nix:** commit nix lockfile ([a742fab](https://github.com/jovulic/zfsilo/commit/a742fab41abbe167201483367e223c53ac7341e8))
* remove random file ([cb24edf](https://github.com/jovulic/zfsilo/commit/cb24edf4cf995fc16592d37730bdbb8de5c7ce38))
* setup check github workflow ([5f5cc2d](https://github.com/jovulic/zfsilo/commit/5f5cc2d46eff6e007c2ca39b223ec32fbd3881bf))
* **src:** remove src directory and its contents ([c784a34](https://github.com/jovulic/zfsilo/commit/c784a34087ccbe45c54ad9e0b5ae9b7c54ce681c))
* **srv:** match giving staging target path its own validator too ([d205ee9](https://github.com/jovulic/zfsilo/commit/d205ee91d3b70a3e46bc150f9e7cf4d9be956198))
* update AGENTS.md ([0b9a074](https://github.com/jovulic/zfsilo/commit/0b9a074c0c91e1cbd5c304d84b2ce33edec8d591))
* update AGENTS.md ([fd53eb2](https://github.com/jovulic/zfsilo/commit/fd53eb2609a2c97a90f8a32b79ba46ea54f59712))
* update AGENTS.md ([433b5b1](https://github.com/jovulic/zfsilo/commit/433b5b16f30ceeaa6e7477713e622be51324ab87))
* update README.md ([894c845](https://github.com/jovulic/zfsilo/commit/894c8457088a1c78a659a2d17552d1d7cfdf1f95))
