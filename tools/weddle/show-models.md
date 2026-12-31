# Using local wake models on the first-generation Shows

The [developer build](README.md) separates the microphone processor from the wake detector. No model is needed to build the daemon. A build without plans does not offer native recognition. The normal TECHO5 wake choices are separate.

To include **Computer (Native)**, obtain compatible assets from hardware you own and are authorized to use. Supply **converted ENE1 plans**, not a raw firmware file, vendor library or TFLite model. This release does not include those assets or a conversion guide.

| Target | Put these files in a private directory |
| --- | --- |
| `crown` (Show 8) | `crown_computer.ene` |
| `checkers` (Show 5) | `odyssey_encoder.ene` and `odyssey_msww.ene` from the same model family |

Checkers uses Odyssey in this build, not the original Show 5 Kaldi graph. The Crown and Odyssey layouts are not interchangeable. For interruption during a reply, the plans must also contain a supported Stop detector.

Set `WEDDLE_PLANS` to that directory's absolute path alongside `WEDDLE_NATIVE=1` in the [local image commands](README.md#local-images). The build copies only the listed files into `/usr/share/techo5/owner-ene` in that slot. Staging checks the header, not model behavior. The runtime validates plans before advertising words. Keep the staging directory, temporary build outputs and finished image private. Changing plans means rebuilding the slot, not overwriting shared device state.

After boot, select **Computer (Native)** in the wake picker. The saved ID is `ene_computer`; an existing `computer` selection does not switch automatically. Check for an advancing `strict-exclusive` counter in `/run/techo5/voice/health`, confirm the wake selection and test mute, wake and interruption before depending on it. A healthy processor alone doesn't establish that a word was detected.

Use only the kernel and modules for the matching board. Keep a working slot, device backup and recovery path. These source projects do not include any household settings, SSH keys or Home Assistant registrations.
