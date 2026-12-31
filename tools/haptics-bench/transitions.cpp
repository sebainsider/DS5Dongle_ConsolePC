// Real WDL, Opus and packetization with simulated USB, time and BT delivery.
#define TRANSITION_TEST
#include "bench.cpp"
#include "opus.h"

bool bt_write(const uint8_t *, uint16_t);
#include "audio.inc"

static unsigned received, with_sound, speaker_blocks, delay_ms, start_ms, previous, max_gap;
static bool strict_timing;
static OpusDecoder *monitor;
static std::deque<std::pair<unsigned, audio_spk_element>> delayed;

// The quantizer maps this PCM exactly back to the block number on each side.
static int code(unsigned i) { return 1 + i % 100; }

bool bt_write(const uint8_t *p, uint16_t n) {
    const unsigned frames = cfg.packet_mode ? 1 : 2;
    const bool speaker = p[0] != 0x32;
    assert(p[0] == (speaker ? (frames == 1 ? 0x36 : 0x39) : 0x32));
    assert(n == (speaker ? (frames == 1 ? 398 : 547) : 142));
    const unsigned off = !speaker ? 10 : frames == 1 ? 13 : 12;
    assert(p[off - 2] == (frames == 1 ? 0x92 : 0xd2));
    // All three layouts put the frame counter before the haptics TLV.
    // Check the transmitted value, including both speaker gate edges.
    assert(p[off - 3] == static_cast<uint8_t>(254 + received));
    for (unsigned i = 0; i < frames; ++i) {
        for (unsigned j = 0; j < 32; ++j) {
            const auto *x = p + off + i * 64 + j * 2;
            assert(int8_t(x[0]) == code(received) && int8_t(x[1]) == -code(received));
        }
        if (speaker) {
            ++speaker_blocks;
            const auto *opus = p + (frames == 1 ? 79 : 142) + i * 200;
            float pcm[480 * 2];
            assert(opus_decode_float(monitor, opus, 200, pcm, 480, 0) == 480);
            bool audible = false;
            for (float v : pcm) if (std::abs(v) > 0.01f) audible = true;
            if (audible) ++with_sound;
            if (strict_timing) {
                const unsigned end = (received + 1) * 512;
                if (end <= start_ms * 48) assert(!audible);
                // Allow the CELT lookahead when a short click straddles a block.
                if (end >= start_ms * 48 + 512) assert(with_sound);
            }
        }
        ++received;
    }
    max_gap = std::max(max_gap, tick - previous);
    previous = tick;
    if (strict_timing) {
        const unsigned ready_ms = (received * 512 + 47) / 48;
        assert(tick == ready_ms + (speaker ? delay_ms : 0));
        if (ready_ms > start_ms) assert(speaker);
    }
    return true;
}

static void begin(unsigned mode, unsigned start, unsigned delay, bool strict = true) {
    audio_reset_output();
    packetCounter = 254;
    cfg.packet_mode = mode;
    cfg.speaker_select = 0;
    cfg.audio_buffer_length = 48;
    strict_timing = strict;
    start_ms = start;
    delay_ms = delay;
    received = with_sound = speaker_blocks = previous = max_gap = tick = 0;
    delayed.clear();
    assert(opus_decoder_ctl(monitor, OPUS_RESET_STATE) == OPUS_OK);
}

static void pump(bool sound, bool stall = false, int volume = 6000) {
    for (unsigned i = 0; i < 48; ++i) {
        const unsigned sample = tick * 48 + i;
        const int value = 258 * code(sample / 512);
        frame[4*i] = frame[4*i+1] = sound ? (sample % 48 < 24 ? volume : -volume) : 0;
        frame[4*i+2] = value;
        frame[4*i+3] = -value;
    }
    ++tick;
    available = true;
    audio_loop();
    if (!stall && queue_get_level(&audio_fifo)) {
        speaker_proc();
        audio_spk_element encoded{};
        assert(queue_try_remove(&audio_spk_fifo, &encoded));
        delayed.emplace_back(tick + delay_ms, encoded);
    }
    while (!delayed.empty() && delayed.front().first <= tick) {
        assert(queue_try_add(&audio_spk_fifo, &delayed.front().second));
        delayed.pop_front();
    }
    audio_loop();
}

int main() {
    audio_init();
    assert(init_speaker() && silence_valid);
    int err;
    monitor = opus_decoder_create(48000, 2, &err);
    assert(err == OPUS_OK);
    for (unsigned mode : {0, 1}) {
        for (unsigned delay : {0, 1, 3}) {
            unsigned worst = 0;
            for (unsigned start = 64; start < 128; ++start) {
                begin(mode, start, delay);
                while (tick < 192 + delay) pump(tick >= start);
                assert(received == 18 && with_sound);
                worst = std::max(worst, max_gap);
            }
            printf("mode=%u delay=%u ms, 64 onsets, max interval=%u ms\n", mode, delay, worst);
        }
        // No later audio to mask a missed start, even one USB tick from a boundary.
        for (unsigned start = 64; start < 128; ++start) {
            begin(mode, start, 1);
            while (tick < 193) pump(tick == start);
            assert(received == 18 && with_sound);
        }
        // Short USB reads and 32-bit block wrap must preserve both channels.
        begin(mode, 0, 0, false);
        usb_block = UINT32_MAX - 1;
        for (unsigned samples = 0; samples < 512 * 6;) {
            const unsigned count = std::min(1 + (tick * 19) % 48, 512 * 6 - samples);
            for (unsigned j = 0; j < count; ++j) {
                const auto value = 258 * code((samples + j) / 512);
                frame[4*j] = frame[4*j+1] = 5000;
                frame[4*j+2] = value;
                frame[4*j+3] = -value;
            }
            ++tick;
            frame_bytes = count * 8;
            available = true;
            audio_loop();
            speaker_proc();
            audio_loop();
            samples += count;
            assert(received == samples / (mode ? 512 : 1024) * (mode ? 1 : 2));
        }
        frame_bytes = sizeof frame;
        assert(with_sound);
        // A speaker sample right on the gate threshold must stay haptics-only.
        begin(mode, 0, 0, false);
        while (tick < 64) pump(true, false, SILENCE_LEVEL);
        assert(received == 6 && !speaker_blocks);
        while (tick < 128) pump(true, false, SILENCE_LEVEL + 1);
        assert(received == 12 && speaker_blocks == 6);
        // Cross the 2 s speaker gate repeatedly and wrap the 8-bit packet counter.
        begin(mode, 0, 1, false);
        while (tick < 6401) pump(tick % 2100 < 40);
        assert(received == 600 && max_gap <= (mode ? 12u : 23u));
        assert(speaker_blocks > 550 && speaker_blocks < 600);
        // With frequent state updates in Real Time, release silent Opus
        // early. Each isolated click must still reach the decoder.
        begin(mode, 0, 1, false);
        cfg.polling_rate_mode = 3;
        busy_state_stream = true;
        for (unsigned onset : {0, 645, 1291, 1936}) {
            while (tick < onset) pump(false);
            const unsigned prior_sound = with_sound;
            while (tick < onset + 44) pump(tick == onset);
            assert(with_sound > prior_sound);
            while (tick < onset + 400) pump(false);
            const unsigned prior_blocks = speaker_blocks;
            while (tick < onset + 600) pump(false);
            assert(speaker_blocks == prior_blocks);
        }
        while (tick < 2560) pump(false);
        assert(received == 240 && max_gap <= (mode ? 12u : 23u));
        // Sustained sound must never be trimmed, even under load.
        begin(mode, 0, 1, false);
        while (tick < 641) pump(true);
        assert(received == 60 && speaker_blocks == received && with_sound);
        cfg.polling_rate_mode = 0;
        busy_state_stream = false;
        // Re-enable after the gate expired with one encoded half still pending.
        begin(mode, 0, 0, false);
        while (tick < 2112) pump(tick == 0 || tick >= 2002);
        assert(received == 198 && max_gap <= (mode ? 11u : 22u));
        // With no codec progress the pending packet must survive a full queue.
        begin(mode, 0, 0, false);
        while (tick < 192) pump(true, tick < 100);
        assert(received == 18 && with_sound);
        // A result delivered after a reset must not replace audio of the new stream.
        begin(mode, 0, 0, false);
        while (tick < 11) pump(true, true);
        speaker_proc();
        audio_spk_element stale{};
        assert(queue_try_remove(&audio_spk_fifo, &stale));
        memset(stale.data, 0xff, sizeof stale.data); // decoding this would fail
        begin(mode, 0, 3);
        delayed.emplace_back(12, stale);
        while (tick < 67) pump(true);
        assert(received == 6 && with_sound);
    }
    opus_encoder_destroy(encoder);
    opus_decoder_destroy(monitor);
    puts("PASS: stereo haptics, Opus decode, one-tick clicks, short USB reads, counter wrap, busy and idle gate cycles, stalls and restart.");
}
