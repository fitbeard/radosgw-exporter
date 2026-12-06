# Changelog

## [2.0.0](https://github.com/fitbeard/radosgw-exporter/compare/v1.0.1...v2.0.0) (2026-12-06)


### ⚠ BREAKING CHANGES

* rewrite exporter on go-ceph Admin Ops API with background collection

### Features

* add Prometheus recording and alerting rules for effective RGW quotas ([06c0125](https://github.com/fitbeard/radosgw-exporter/commit/06c01259e1729cb71b58118a543cb3e7620647f6))
* add v2 Grafana dashboards and Prometheus quota recording/alerting rules ([d437a7c](https://github.com/fitbeard/radosgw-exporter/commit/d437a7cbb24fb9c417f5177f188d05a72cbe0ff2))
* add v2 Grafana dashboards for RGW overview and bucket quotas ([6fec616](https://github.com/fitbeard/radosgw-exporter/commit/6fec61632fd826b41f4199d6f244aa60b84d002a))
* rewrite exporter on go-ceph Admin Ops API with background collection ([99bc5ba](https://github.com/fitbeard/radosgw-exporter/commit/99bc5bae50eaf0a56e533ebecabb05f1a9389829))


### Bug Fixes

* harden collectors, user cache, client retries, config, and lifecycle ([0638c95](https://github.com/fitbeard/radosgw-exporter/commit/0638c954a2e100160a2413509eb7c3aac2b4b4c3))
* normalize negative RGW quota limits (e.g. -1024) to -1 ([d5abb40](https://github.com/fitbeard/radosgw-exporter/commit/d5abb40872127000f74a0415c9dd4695d774a0af))


### Documentation

* document v2 Grafana dashboards, Prometheus rules, and go-ceph v0.42.1 ([ebb3179](https://github.com/fitbeard/radosgw-exporter/commit/ebb3179573b0ba0c90862a2ac13791e5ed7f90f7))
* update Kubernetes examples and README for v2 and ghcr.io ([96dedac](https://github.com/fitbeard/radosgw-exporter/commit/96dedac4f6743f8611617d769e8e9aea3b805f88))


### Build & Dependencies

* **deps:** bump docker/build-push-action from 5.3.0 to 5.4.0 ([c562c5d](https://github.com/fitbeard/radosgw-exporter/commit/c562c5d4936a944c747dcbf80539a9749b236cd9))
* **deps:** bump docker/build-push-action from 5.4.0 to 6.0.0 ([f39f705](https://github.com/fitbeard/radosgw-exporter/commit/f39f705bc05c982924dc0e94045900d3b2f09471))
* **deps:** bump docker/build-push-action from 6.0.0 to 6.0.1 ([6ff5143](https://github.com/fitbeard/radosgw-exporter/commit/6ff5143ae361f9486b4e5219e3256f2ec2dcc652))
* **deps:** bump docker/build-push-action from 6.0.1 to 6.0.2 ([34c2d2e](https://github.com/fitbeard/radosgw-exporter/commit/34c2d2e83b20a0f19644510570ce076d0a192e24))
* **deps:** bump docker/build-push-action from 6.0.2 to 6.1.0 ([17ffb4f](https://github.com/fitbeard/radosgw-exporter/commit/17ffb4fd663ec7d0c649023e79d66f102ecf927c))
* **deps:** bump docker/build-push-action from 6.1.0 to 6.2.0 ([d71554f](https://github.com/fitbeard/radosgw-exporter/commit/d71554f5331dfd3adb24c70a65c9a42868b84a96))
* **deps:** bump docker/build-push-action from 6.10.0 to 6.11.0 ([f481581](https://github.com/fitbeard/radosgw-exporter/commit/f4815819b415b7c1bf7da0f8f8da374438d17e29))
* **deps:** bump docker/build-push-action from 6.11.0 to 6.12.0 ([e6e108d](https://github.com/fitbeard/radosgw-exporter/commit/e6e108da12512120c60606eebf870b5837aa995f))
* **deps:** bump docker/build-push-action from 6.12.0 to 6.13.0 ([159fa81](https://github.com/fitbeard/radosgw-exporter/commit/159fa81959219b0d2f313c290712e8a6335ae5f2))
* **deps:** bump docker/build-push-action from 6.13.0 to 6.14.0 ([1387bd0](https://github.com/fitbeard/radosgw-exporter/commit/1387bd0f1d5cbb2091335fbf98bd064c50ed2e4a))
* **deps:** bump docker/build-push-action from 6.14.0 to 6.15.0 ([3345adf](https://github.com/fitbeard/radosgw-exporter/commit/3345adfd2c0e02aa3a57630a0491fa63dfab4869))
* **deps:** bump docker/build-push-action from 6.15.0 to 6.17.0 ([e4ee008](https://github.com/fitbeard/radosgw-exporter/commit/e4ee008a3c1ee3acfe86a98a2e1dc5d6ff9ad0f1))
* **deps:** bump docker/build-push-action from 6.17.0 to 6.18.0 ([3d7d128](https://github.com/fitbeard/radosgw-exporter/commit/3d7d1283a2978cd3ddaa782b87bc54c6b9d0617e))
* **deps:** bump docker/build-push-action from 6.17.0 to 6.18.0 ([bd1d972](https://github.com/fitbeard/radosgw-exporter/commit/bd1d97210e628a91930c8b325bfa1d9c754270ec))
* **deps:** bump docker/build-push-action from 6.2.0 to 6.3.0 ([930e77f](https://github.com/fitbeard/radosgw-exporter/commit/930e77f6fca9881af33cbcd380592ebee5fdecc6))
* **deps:** bump docker/build-push-action from 6.3.0 to 6.4.0 ([ce7a3dc](https://github.com/fitbeard/radosgw-exporter/commit/ce7a3dc82ac206e76a3199b82de3cc879b6496d3))
* **deps:** bump docker/build-push-action from 6.4.0 to 6.4.1 ([8afad5a](https://github.com/fitbeard/radosgw-exporter/commit/8afad5a5ce7d209b2362e58c948278017f927d06))
* **deps:** bump docker/build-push-action from 6.4.1 to 6.5.0 ([687f985](https://github.com/fitbeard/radosgw-exporter/commit/687f985369af1008edca1f0379bc6efb676d4cbd))
* **deps:** bump docker/build-push-action from 6.5.0 to 6.6.0 ([06c7668](https://github.com/fitbeard/radosgw-exporter/commit/06c7668b2f91202302990822b1d75eacefb44988))
* **deps:** bump docker/build-push-action from 6.6.0 to 6.6.1 ([2f08bda](https://github.com/fitbeard/radosgw-exporter/commit/2f08bdafbe98b1c2cf9a8e6d622add439ec0ddbc))
* **deps:** bump docker/build-push-action from 6.6.1 to 6.7.0 ([dc11d08](https://github.com/fitbeard/radosgw-exporter/commit/dc11d08f7da340810585a4f0b172b2d1f954ebd0))
* **deps:** bump docker/build-push-action from 6.7.0 to 6.9.0 ([e2c47a4](https://github.com/fitbeard/radosgw-exporter/commit/e2c47a42355ca137f30f9ee016fecddd9c25684e))
* **deps:** bump docker/build-push-action from 6.9.0 to 6.10.0 ([a2dedbf](https://github.com/fitbeard/radosgw-exporter/commit/a2dedbff028e7c34c366cfa0364ab5f29a473d25))
* **deps:** bump docker/login-action from 3.1.0 to 3.2.0 ([fee322c](https://github.com/fitbeard/radosgw-exporter/commit/fee322c5d40ca26a05f3ee11620a2a37411f2c81))
* **deps:** bump docker/login-action from 3.2.0 to 3.3.0 ([c66e975](https://github.com/fitbeard/radosgw-exporter/commit/c66e975cf3daf901711b2e9ab98c4f20ff734d80))
* **deps:** bump docker/login-action from 3.3.0 to 3.4.0 ([2ab476a](https://github.com/fitbeard/radosgw-exporter/commit/2ab476ae72bbf73ae5ca1667251b9bb026169528))
* **deps:** bump docker/login-action from 3.4.0 to 3.5.0 ([18713b7](https://github.com/fitbeard/radosgw-exporter/commit/18713b7aecbe4d1c4b998ff13c2b16ad0a89f026))
* **deps:** bump docker/setup-buildx-action from 3.3.0 to 3.4.0 ([de7af30](https://github.com/fitbeard/radosgw-exporter/commit/de7af304ee4b206c6956030753fedc15a2b2ad37))
* **deps:** bump docker/setup-buildx-action from 3.4.0 to 3.5.0 ([9a64f4a](https://github.com/fitbeard/radosgw-exporter/commit/9a64f4a4b6bf530f5e8606c8c2ccd08612dcc89f))
* **deps:** bump docker/setup-buildx-action from 3.5.0 to 3.6.1 ([cf4582c](https://github.com/fitbeard/radosgw-exporter/commit/cf4582c8184facda546d265f569cbb6ab4cdd6ed))
* **deps:** bump docker/setup-buildx-action from 3.6.1 to 3.7.0 ([a3fb12c](https://github.com/fitbeard/radosgw-exporter/commit/a3fb12cb1eea2b580a301078f2daf94d27a57904))
* **deps:** bump docker/setup-buildx-action from 3.7.0 to 3.7.1 ([7e7033a](https://github.com/fitbeard/radosgw-exporter/commit/7e7033a7532b7459abfd84bdb886b405c3b499bd))
* **deps:** bump docker/setup-buildx-action from 3.7.1 to 3.8.0 ([f8eb323](https://github.com/fitbeard/radosgw-exporter/commit/f8eb3238df4fd544bdde38687be79252eb855d23))
* **deps:** bump docker/setup-buildx-action from 3.8.0 to 3.9.0 ([e9efab0](https://github.com/fitbeard/radosgw-exporter/commit/e9efab014420949a7723a210a4e3db32426c655b))
* **deps:** bump docker/setup-buildx-action from 3.9.0 to 3.10.0 ([c591e71](https://github.com/fitbeard/radosgw-exporter/commit/c591e71a4bce669e666c5097416707841fdc338d))
* **deps:** bump docker/setup-qemu-action from 3.0.0 to 3.1.0 ([d62333f](https://github.com/fitbeard/radosgw-exporter/commit/d62333ff7581850c096800b37bfe3cff387864a2))
* **deps:** bump docker/setup-qemu-action from 3.1.0 to 3.2.0 ([83a1fea](https://github.com/fitbeard/radosgw-exporter/commit/83a1feacb126953d9f9a9d35e41e842bcd4263e0))
* **deps:** bump docker/setup-qemu-action from 3.2.0 to 3.3.0 ([bbfc5d5](https://github.com/fitbeard/radosgw-exporter/commit/bbfc5d5f5c7335fc2d3cb4042227652963960ad3))
* **deps:** bump docker/setup-qemu-action from 3.3.0 to 3.4.0 ([1125e5a](https://github.com/fitbeard/radosgw-exporter/commit/1125e5a024e26a3d6469d929eacd1b55e8b1f075))
* **deps:** bump docker/setup-qemu-action from 3.4.0 to 3.5.0 ([04f2586](https://github.com/fitbeard/radosgw-exporter/commit/04f25869368cc6f97cd85a5feaaea79c94f83632))
* **deps:** bump docker/setup-qemu-action from 3.5.0 to 3.6.0 ([f5b0b86](https://github.com/fitbeard/radosgw-exporter/commit/f5b0b8619d8382fb16576c6a2a27fa0081129577))
* **deps:** bump golangci/golangci-lint-action from 4 to 5 ([ffcfe2a](https://github.com/fitbeard/radosgw-exporter/commit/ffcfe2a68c55a6b37023b34bf503bd469f936eca))
* **deps:** bump golangci/golangci-lint-action from 5 to 6 ([de6f81b](https://github.com/fitbeard/radosgw-exporter/commit/de6f81b7fec56140efb2a9a18f0397386a6183d3))
* **deps:** bump golangci/golangci-lint-action from 5 to 6 ([454b99b](https://github.com/fitbeard/radosgw-exporter/commit/454b99b1cbccd6e5f3acf3ebca8b78e38f97eab9))
* **deps:** bump goreleaser/goreleaser-action from 5 to 6 ([47cd93a](https://github.com/fitbeard/radosgw-exporter/commit/47cd93af75658a199657507cdcda3ac917cdc247))
