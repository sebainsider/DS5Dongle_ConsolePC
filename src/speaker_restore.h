#pragma once

#include <cstddef>
#include <cstring>
#include "utils.h"

// The USB playback master advertises -100 to 0 dB, in 1 dB steps. Use the
// same scale for the initial device state and subsequent UAC SET_CURs.
inline uint8_t speaker_level_from_db(float db) {
    if (db >= 0) return 100;
    if (!(db > -100)) return 0;
    return static_cast<uint8_t>(100.0f + db);
}

// The host can open playback without sending a volume SET_CUR. A host
// command, even an explicit zero, takes priority over the endpoint default.
class SpeakerRestore {
public:
    void connected(const uint8_t address[6], bool master_muted) {
        if (std::memcmp(peer, address, sizeof(peer)) != 0) {
            *this = {};
            std::memcpy(peer, address, sizeof(peer));
        }
        usb_muted = master_muted;
        linked = true;
        last_level = last_source = 0;
        request();
    }

    void disconnected() {
        linked = false;
        attempts = 0;
    }

    void request() { attempts = 3; }

    // USB and game mute are independent. A game can update the mic and
    // clear the speaker bit while the USB playback master is still muted.
    void set_usb_mute(bool value) {
        if (usb_muted != value) request();
        usb_muted = value;
    }

    // The USB endpoint may stay up while Bluetooth is down. Preserve accepted
    // changes for this peer, including a mute during the disconnect.
    void filter(SetStateData &state, size_t length = sizeof(SetStateData)) {
        // The HID transport zero-pads short reports. Those zeros are not
        // commands to set the level to zero or unmute the controller.
        if (length <= offsetof(SetStateData, VolumeSpeaker)) state.AllowSpeakerVolume = 0;
        if (length < 10) state.AllowAudioMute = 0;
        if (state.AllowAudioMute) {
            if (hid_muted != bool(state.SpeakerMute)) request();
            hid_muted = state.SpeakerMute;
            state.SpeakerMute = speaker_muted();
        }
        if (state.AllowSpeakerVolume) {
            level = state.VolumeSpeaker;
            known = true;
            // A controller can lose its mute bit on reconnect. Keep the real
            // level for unmute, but never send it while muted.
            if (speaker_muted()) state.VolumeSpeaker = 0;
        }
    }

    bool speaker_muted() const { return usb_muted || hid_muted; }
    bool pending(bool uac_locked) const {
        return linked && attempts != 0 && (known || !uac_locked);
    }

    // Send only the speaker field. AllowAudioMute would also change the mic,
    // headphones and actuators. A subsequent unmute restores the stored level.
    void restore(float usb_db, bool uac_locked, bool (*send)(const SetStateData &)) {
        if (!pending(uac_locked)) return;
        SetStateData state{};
        state.AllowSpeakerVolume = 1;
        const uint8_t target = known ? level : speaker_level_from_db(usb_db);
        state.VolumeSpeaker = speaker_muted() ? 0 : target;
        --attempts;
        if (send(state)) {
            attempts = 0;
            last_level = state.VolumeSpeaker;
            last_source = known ? 2 : 1;
        }
    }

    // Last restore accepted by the Bluetooth stack on this link. This
    // describes the command, not whether the speaker produced sound.
    uint8_t restored_level() const { return last_level; }
    uint8_t restored_source() const { return last_source; }

private:
    uint8_t peer[6]{};
    uint8_t level = 0;
    uint8_t attempts = 0;
    uint8_t last_level = 0;
    uint8_t last_source = 0;
    bool known = false;
    bool usb_muted = false;
    bool hid_muted = false;
    bool linked = false;
};

inline SpeakerRestore speaker_restore;
