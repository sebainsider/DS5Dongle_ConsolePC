#define TEST_HID_TX
#define TRANSITION_TEST
#include "bench.cpp"
#include "hid_tx_queue.h"

static HidTxQueue tx;
using Bytes = std::vector<uint8_t>;
static std::vector<Bytes> delivered;
static unsigned checksums;

static void checksum(uint8_t *p, size_t len) {
    p[len - 1] = ++checksums; // identifies a new submission
}
bool bt_write(const uint8_t *p, uint16_t len) {
    return tx.enqueue(p, len, 0, checksum);
}
bool bt_write_audio(const uint8_t *p, uint16_t len, uint64_t expires) {
    return tx.enqueue(p, len, expires, checksum);
}
void bt_cancel_audio() { tx.cancel_audio(); }
#include "audio.inc"

static bool ready() { return true; }
static int record_send(const uint8_t *p, uint16_t n) {
    assert(p[0] == 0xa2);
    delivered.emplace_back(p + 1, p + n);
    return 0;
}
static void control(uint8_t id) {
    // Also 0x32, but independent of the playback session.
    uint8_t p[142]{0x32, 0x10, 0x90, 0x3f, id};
    assert(bt_write(p, sizeof(p)));
}
static void start(bool single, bool sound) {
    audio_reset_output();
    tx.clear();
    tx.stats = {};
    delivered.clear();
    cfg.speaker_select = sound ? 0 : 3;
    cfg.packet_mode = single;
    packetCounter = 254;
    reportSeqCounter = 15;
    tick = 0;
}
static void pump(bool speaker_sample = true) {
    for (unsigned i = 0; i < 48; ++i) {
        const unsigned sample = tick * 48 + i;
        frame[4*i] = speaker_sample && cfg.speaker_select == 0 ? 6000 : 0;
        frame[4*i+2] = 258 * (1 + (sample / 512) % 120);
    }
    ++tick;
    available = true;
    audio_loop();
    audio_raw_element raw{};
    if (queue_try_remove(&audio_fifo, &raw)) {
        audio_spk_element encoded{};
        encoded.block = raw.block;
        memset(encoded.data, 0x55, sizeof(encoded.data));
        assert(queue_try_add(&audio_spk_fifo, &encoded));
    }
    audio_loop();
}

// A cold speaker start and the return to haptics-only must both preserve
// the wire counter, even when the first mixed report wraps it back to 0.
static void speaker_transition(bool single) {
    start(single, true);
    while (tick < 2176) {
        pump(tick == 22);
        tx.service(time_us_64(), ready, record_send);
    }
    const unsigned frames = single ? 1 : 2;
    unsigned block = 0, changes = 0;
    bool was_mixed = false;
    for (const auto &p : delivered) {
        const bool mixed = p[0] != 0x32;
        if (mixed != was_mixed) ++changes;
        was_mixed = mixed;
        if (mixed) assert(p[0] == (single ? 0x36 : 0x39));
        const unsigned offset = mixed ? (single ? 13 : 12) : 10;
        assert(p[offset - 3] == static_cast<uint8_t>(254 + block));
        for (unsigned i = 0; i < frames; ++i) {
            assert(p[offset + 64 * i] == 1 + block % 120);
            ++block;
        }
    }
    assert(block == 204 && changes == 2 && !was_mixed);
}

static void busy_speaker_tail(bool single, bool realtime, bool busy) {
    start(single, true);
    cfg.polling_rate_mode = realtime ? 3 : 2;
    busy_state_stream = false;
    // Keep haptics running. Start a stream of control updates *after*
    // the click, then stop it. Silence must not reopen the speaker.
    unsigned next_block = 0;
    while (tick < 1024) {
        busy_state_stream = busy && tick >= 150 && tick < 520;
        pump(tick < 40 || (tick >= 700 && tick < 740));
        tx.service(time_us_64(), ready, record_send);
        if (delivered.empty()) continue;
        const auto &p = delivered.back();
        const bool mixed = p[0] != 0x32;
        if (tick >= 50 && tick <= 335) assert(mixed);
        if (tick >= 380 && tick < 700) assert(mixed == !(realtime && busy));
        if (tick >= 730) assert(mixed);
        const unsigned off = mixed ? (single ? 13 : 12) : 10;
        assert(p[off - 3] == static_cast<uint8_t>(254 + next_block));
        for (unsigned i = 0; i < (single ? 1u : 2u); ++i) {
            assert(p[off + 64 * i] == 1 + next_block % 120);
            ++next_block;
        }
        delivered.clear();
    }
    assert(next_block == 96);
    cfg.polling_rate_mode = 0;
    busy_state_stream = false;
}

static void full_queue(bool single, bool sound) {
    start(single, sound);
    for (unsigned id = 0; id < tx.CAPACITY; ++id) control(id);
    const unsigned recovered = audio_queue_recovered;
    while (tick < (single ? 11u : 22u)) pump();
    assert(pending.count == (single ? 1 : 2) && tx.stats.full == 1);
    assert(packetCounter == 254 && reportSeqCounter == 15);
    const auto deadline = pending.expires_us;
    tx.service(time_us_64(), ready, record_send); // one entry becomes available
    pump();
    assert(!pending.count && reportSeqCounter == 0 && packetCounter == (single ? 255 : 0));
    assert(audio_queue_recovered == recovered + 1);
    for (unsigned i = 1; i < tx.CAPACITY; ++i) tx.service(time_us_64(), ready, record_send);
    assert(tx.depth() == 1 && delivered.size() == tx.CAPACITY);
    for (unsigned i = 0; i < tx.CAPACITY; ++i) assert(delivered[i][4] == i);
    const auto before = checksums;
    Bytes attempted;
    tx.service(deadline - 500, ready, [&](const uint8_t *p, uint16_t n) {
        attempted.assign(p + 1, p + n);
        return 1;
    });
    tx.service(deadline - 251, ready, record_send);
    assert(tx.depth() == 1 && tx.stats.errors == 1);
    tx.service(deadline - 250, ready, record_send);
    assert(tx.empty() && checksums == before && tx.stats.recovered == 1);
    assert(delivered.back() == attempted && tx.stats.sent_audio == 1);
    assert(attempted[0] == (sound ? (single ? 0x36 : 0x39) : 0x32));
    assert(attempted[1] == 0xf0);
    const unsigned offset = sound ? (single ? 13 : 12) : 10;
    assert(attempted[offset] == 1 && (single || attempted[offset + 64] == 2));
    assert(attempted[sound ? (single ? 10 : 9) : 7] == 254);
    tx.service(deadline, ready, record_send);
    assert(delivered.size() == tx.CAPACITY + 1);
}

static void expiry_and_sessions() {
    start(false, false);
    while (tick < 22) pump();
    control(1);
    tx.service(time_us_64(), [] { return false; }, record_send);
    assert(tx.depth() == 2 && !tx.stats.errors);
    tx.service(time_us_64() + TX_WINDOW_US, ready, record_send);
    assert(tx.empty() && tx.stats.expired == 1 && delivered.size() == 1 && delivered[0][4] == 1);
    control(2);
    while (tick < 43) pump();
    control(3);
    audio_reset_output();
    assert(tx.depth() == 2 && tx.stats.cancelled == 1);
    tx.service(time_us_64(), ready, record_send);
    tx.service(time_us_64(), ready, record_send);
    assert(delivered[1][4] == 2 && delivered[2][4] == 3);
    control(4);
    tx.clear();
    tx.service(time_us_64(), ready, record_send);
    assert(delivered.size() == 3);
}

static void persistent_pressure() {
    start(false, false);
    const unsigned expired = audio_queue_expired;
    for (unsigned id = 0; id < tx.CAPACITY; ++id) control(id);
    while (tick < 54) pump();
    assert(audio_queue_expired == expired + 2);
    tx.clear();
    while (tick < 64) pump();
    tx.service(time_us_64(), ready, record_send);
    assert(delivered.size() == 1 && delivered[0][10] == 5 && delivered[0][74] == 6);
    control(5);
    control(6);
    for (unsigned i = 0; i < 3; ++i)
        tx.service(time_us_64() + i * 250, ready, [](const uint8_t *, uint16_t) { return 2; });
    assert(tx.stats.failed == 1 && tx.stats.errors == 3 && tx.depth() == 1);
    tx.service(time_us_64() + 750, ready, record_send);
    assert(delivered.back()[4] == 6);
}

// Fixed-rate HID state + PCM, including recurring busy periods and
// transient L2CAP rejections. The simulated driver accepts at most one
// report per poll. Check the transmitted channel, not just packet creation.
static void mixed_stream(bool single, bool sound, unsigned hz) {
    start(single, sound);
    unsigned controls = 0, attempts = 0;
    while (tick < 1280) {
        pump();
        if (controls * 1000 < hz * tick) control(controls++);
        for (unsigned offset = 0; offset < 1000; offset += 250) {
            tx.service(time_us_64() + offset, [] { return tick % 50 >= 3; },
                [&](const uint8_t *p, uint16_t n) {
                    if (++attempts % 17 == 0) return 1;
                    return record_send(p, n);
                });
        }
    }
    assert(tx.empty() && tx.stats.recovered > 0 && tx.stats.errors == tx.stats.recovered);
    assert(!tx.stats.full && !tx.stats.expired && !tx.stats.failed);
    unsigned blocks = 0, states = 0;
    for (const auto &p : delivered) {
        if (p[2] == 0x90) {
            assert(p[4] == static_cast<uint8_t>(states++));
        } else {
            const unsigned offset = sound ? (single ? 13 : 12) : 10;
            assert(p[offset] == ++blocks);
            if (!single) assert(p[offset + 64] == ++blocks);
        }
    }
    assert(blocks == 120 && states == controls);
    printf("single=%d speaker=%d states/s=%u blocks=%u states=%u recovered=%u\n",
           single, sound, hz, blocks, states, static_cast<unsigned>(tx.stats.recovered));
}

int main() {
    audio_init();
    for (bool single : {false, true}) {
        speaker_transition(single);
        busy_speaker_tail(single, true, true);
        busy_speaker_tail(single, true, false);
        busy_speaker_tail(single, false, true);
        for (bool sound : {false, true}) {
            full_queue(single, sound);
            for (unsigned hz : {240, 400, 500}) mixed_stream(single, sound, hz);
        }
    }
    expiry_and_sessions();
    persistent_pressure();
}
