# Visor release checklist

- [ ] Review all distributable files, scan for credentials and private endpoints, and verify the license and icon rights.
- [ ] Align VERSION.json, Android versionCode and versionName, Cargo version and Go build defaults. Increment the build number before OTA distribution.
- [ ] Run CI, including Go race tests, Rust tests, Swift compilation, Android tests and a Compose health probe.
- [ ] Test first launch without a relay, Wi-Fi discovery on UDP 18923, Mac approval and rejection, Tailscale QR, switching relays, revocation and clearing settings. Verify no admin credential is shared. See [regressions](docs/DEFECT_PREVENTION.md).
- [ ] Check 1180×760 and 900×620 layouts, long input, Chinese IME selection, blur, Escape and both menu bar themes. Check Android keyboard insets, sharing, notification and adaptive launcher masks.
- [ ] On physical devices test capture permissions, control, voice, transfer, clipboard, mobile data failover and an OTA upgrade signed by the same key.
- [ ] Set ANDROID_KEYSTORE_BASE64, ANDROID_STORE_PASSWORD, ANDROID_KEY_ALIAS and ANDROID_KEY_PASSWORD for GitHub distribution. Without these the runner uses a temporary debug identity and later installs may require uninstalling the old build.
- [ ] For local macOS distribution set VISOR_SIGN_IDENTITY to an installed signing identity. CI defaults to ad hoc signing without notarization. Verify the app, daemon and capture signatures before distribution.
- [ ] Inspect all three release assets and obtain approval before pushing a version tag. The release workflow publishes on v* tags.
- [ ] DEF-119 Check bottom horizontal and right vertical scrolling, corner axis lock and two-finger slow scrolling without right-click.
- [ ] DEF-120 Run SelectionGestureTest. Check slow pointer motion, press drift, a second contact at 220 ms followed by a 180 ms pause, and a single mouse_up on tap, interruption or before a selection shortcut.
- [ ] DEF-121 Run ReferenceChainTest and the relay and screen queue tests. Verify fast dragging and scrolling over UDP and a self-hosted relay under packet loss. Check that playback resumes on a keyframe, audio and input remain responsive, and each mode uses its configured bitrate.
- [ ] DEF-122/125/128 Run the Go stream and relay tests, FecFrameAssemblerTest and ReferenceChainTest. Check 2–32 Mbps adaptation, 2 MiB keyframes with and without partial input, and recovery after packet loss.
- [ ] DEF-123/124 Run SurfaceRecoveryTest. Leave a live session, resume it and manually open picture-in-picture. Check for unexpected codec changes.
- [ ] DEF-126/127/132 Run ImaAdpcmCodecTest and AdaptiveAudioBufferTest. Verify stereo playback with implicit PCM16, legacy IMA fallback and a lost UDP acknowledgment.
- [ ] DEF-129/133 Test relay reconnection and curtain receipts without a callback. Check the new session stays active.
- [ ] DEF-130 Run scripts/test-capture-media.sh on macOS. Check stereo Opus and a single sharp frame after 250 ms of inactivity.
