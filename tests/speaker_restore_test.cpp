#include <cassert>
#include "speaker_restore.h"

static int sends;
static bool accepted;
static uint8_t sent_level;

static bool send(const SetStateData &state) {
    ++sends;
    sent_level = state.VolumeSpeaker;
    const auto bytes = reinterpret_cast<const uint8_t *>(&state);
    assert(bytes[0] == 0x20);
    for (size_t i = 1; i < sizeof(state); ++i) {
        if (i != 5) assert(bytes[i] == 0);
    }
    return accepted;
}

static constexpr uint8_t a[6]{1,2,3,4,5,6}, b[6]{1,2,3,4,5,7};

static void cold_start() {
    SpeakerRestore speaker;
    accepted = true;
    speaker.request();
    speaker.restore(0, false, send);
    assert(sends == 0); // no controller
    speaker.connected(a, false);
    speaker.restore(0, true, send);
    assert(!speaker.pending(true) && sends == 0); // UAC locked
    assert(speaker.restored_source() == 0);
    speaker.restore(0, false, send);
    assert(sends == 1 && sent_level == 100 && speaker.restored_source() == 1);
    assert(speaker.restored_level() == 100 && !speaker.pending(false));
    speaker.restore(0, false, send);
    assert(sends == 1); // no repeated writes on the input path

    // The initial level isn't a host command. Re-read the endpoint if the
    // stream reopens before any SET_CUR or HID volume report arrives.
    speaker.request();
    speaker.restore(-27, false, send);
    assert(sends == 2 && sent_level == 73);
    speaker.request();
    speaker.restore(-100, false, send);
    assert(sends == 3 && sent_level == 0);
    assert(speaker_level_from_db(-128) == 0 && speaker_level_from_db(8) == 100);

    speaker.connected(b, true);
    assert(speaker.restored_source() == 0);
    speaker.restore(0, false, send);
    assert(sends == 4 && sent_level == 0);
    SetStateData game_mic{.AllowAudioMute = 1, .MicMute = 1};
    speaker.filter(game_mic);
    assert(game_mic.SpeakerMute && game_mic.MicMute);
    speaker.set_usb_mute(false);
    speaker.restore(-12, false, send);
    assert(sends == 5 && sent_level == 88);
    SetStateData level{.AllowSpeakerVolume = 1, .VolumeSpeaker = 61};
    speaker.request();
    speaker.filter(level);
    speaker.restore(0, true, send); // accepted HID despite UAC lock
    assert(sends == 6 && sent_level == 61 && speaker.restored_source() == 2);
}

static void reconnect() {
    sends = 0;
    accepted = false;
    SpeakerRestore speaker;
    SetStateData level{};
    level.AllowSpeakerVolume = 1;
    level.VolumeSpeaker = 73;

    speaker.connected(a, false);
    auto truncated = level;
    speaker.filter(truncated, 5);
    assert(!truncated.AllowSpeakerVolume);
    SetStateData filtered{.AllowHeadphoneVolume = 1, .VolumeSpeaker = 99};
    speaker.filter(filtered);
    speaker.restore(0, true, send);
    assert(!speaker.pending(true) && sends == 0);

    speaker.filter(level);
    speaker.disconnected();
    level.VolumeSpeaker = 38;
    speaker.filter(level);
    speaker.restore(0, false, send);
    assert(sends == 0);
    speaker.connected(a, false);
    speaker.restore(0, false, send);
    assert(sends == 1 && sent_level == 38 && speaker.pending(false));
    assert(speaker.restored_source() == 0);

    // A new command wins between retries, including explicit volume zero.
    level.VolumeSpeaker = 0;
    speaker.filter(level);
    accepted = true;
    speaker.restore(0, false, send);
    speaker.restore(0, false, send);
    assert(sends == 2 && sent_level == 0 && !speaker.pending(false));

    // Mute must suppress a nonzero level without changing mic or headset.
    level.VolumeSpeaker = 61;
    speaker.filter(level);
    speaker.disconnected();
    SetStateData mute{.AllowAudioMute = 1, .SpeakerMute = 1};
    speaker.filter(mute);
    speaker.set_usb_mute(true);
    speaker.set_usb_mute(false);
    assert(speaker.speaker_muted()); // game still muted
    speaker.connected(a, false);
    SetStateData unmute{.AllowAudioMute = 1};
    auto partial = unmute;
    speaker.filter(partial, 9);
    assert(!partial.AllowAudioMute);
    speaker.restore(0, false, send);
    assert(sends == 3 && sent_level == 0 && speaker.speaker_muted());
    level.VolumeSpeaker = 80;
    speaker.filter(level);
    assert(level.VolumeSpeaker == 0);
    speaker.filter(unmute);
    speaker.restore(0, false, send);
    assert(sends == 4 && sent_level == 80 && !speaker.speaker_muted());

    speaker.request();
    accepted = false;
    for (int i = 0; i < 20; ++i) speaker.restore(0, false, send);
    assert(sends == 7 && !speaker.pending(false));
    speaker.connected(b, false);
    accepted = true;
    speaker.restore(-30, false, send);
    assert(sends == 8 && sent_level == 70 && speaker.restored_source() == 1);
}

int main() {
    cold_start();
    reconnect();
}
