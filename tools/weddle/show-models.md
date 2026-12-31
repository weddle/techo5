# Using local wake models on the first-generation Shows

The [developer build](README.md) separates the microphone processor from the wake detector. No model is needed to build the daemon. Without compatible models, native recognition is unavailable. The normal TECHO5 wake choices are separate.

To include **Computer (Native)**, use an original model directory from hardware you own and are authorized to use. No conversion is needed. Keep `pryon.manifest` and `pryon.config` at the root, with **all** original sidecars and subdirectories in place. The graphs below are relative to that root.

| Target | Required ONNX graphs |
| --- | --- |
| `crown` (Show 8) | `int16_streaming.onnx` |
| `checkers` (Show 5) | `encoder/primed_encoder.int8-streaming.onnx` and `multi-wakeword-wakeworddecoder/odyssey_msww.streaming.fixed.int8.onnx` |

Checkers uses Odyssey in this build, not the original Show 5 Kaldi graph. The Crown and Odyssey layouts are not interchangeable. For interruption during a reply, the model must also support Stop.

Set `WEDDLE_MODELS` to that directory's absolute path alongside `WEDDLE_NATIVE=1` in the [local image commands](README.md#local-images). **The whole directory is copied** to `/usr/share/techo5/owner-ene` in the slot. Use a dedicated directory, not a firmware tree or a folder containing unrelated files. Staging checks required filenames and rejects links and special files. The runtime validates the model before advertising words. Keep inputs, temporary build outputs and finished images private. Rebuild the slot to change models.

After boot, select **Computer (Native)** in the wake picker. The saved ID is `ene_computer`; an existing `computer` selection does not switch automatically. Check for an advancing `strict-exclusive` counter in `/run/techo5/voice/health`, confirm the wake selection and test mute, wake and interruption before depending on it. A healthy processor alone doesn't establish that a word was detected.

Use only the kernel and modules for the matching board. Keep a working slot, device backup and recovery path. These source projects do not include any household settings, SSH keys or Home Assistant registrations.
