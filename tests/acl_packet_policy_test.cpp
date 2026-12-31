#include "acl_packet_policy.h"

#include <cassert>

using Policy = AclPacketPolicy;

// Model a game sending 78-byte state updates alongside audio. Frame
// boundaries are multiples of 32 samples at 3 kHz.
static void stream(unsigned hz, unsigned bytes, unsigned frames, bool overload) {
    Policy policy;
    policy.connected(0);
    const uint64_t start = 5'000'000;
    assert(policy.change(start, true) == Policy::ONE_SLOT);
    policy.requested(start, Policy::ONE_SLOT);
    policy.completed();

    unsigned controls = 0, audio = 0;
    bool changed = false;
    while (true) {
        const uint64_t control_at = controls * 1'000'000ull / hz;
        const uint64_t audio_at = audio * frames * 32'000ull / 3;
        const uint64_t at = control_at <= audio_at ? control_at : audio_at;
        if (at >= 3'000'000) break;
        if (control_at <= audio_at) {
            policy.queued(start + at, 78, 1);
            ++controls;
        } else {
            policy.queued(start + at, bytes, 1);
            ++audio;
        }
        const auto change = policy.change(start + at, true);
        if (change == Policy::NONE) continue;
        assert(overload && !changed && at < 100'000 && change == Policy::NORMAL);
        policy.requested(start + at, change);
        policy.completed();
        changed = true;
    }
    assert(changed == overload);
    if (overload) {
        assert(policy.change(start + 4'400'000, true) == Policy::NONE);
        assert(policy.change(start + 4'500'000, true) == Policy::ONE_SLOT);
    }
}

// A game can already be sending HID updates when a sound starts. Do
// not wait for a backlog, or carry the burst across a reconnect.
static void speaker_onset() {
    Policy p;
    const uint64_t t = 0x100000000ull;
    p.connected(t - 5'000'000);
    p.requested(t, Policy::ONE_SLOT);
    p.completed();
    for (unsigned i = 0; i < 4; ++i) {
        p.queued(t + i * 4'000, 78, 1);
    }
    p.queued(t + 13'000, 142, 1);
    assert(p.change(t + 13'000, true) == Policy::NONE);
    p.queued(t + 14'000, 547, 1);
    assert(p.change(t + 14'000, true) == Policy::NORMAL);
    p.requested(t + 14'000, Policy::NORMAL);
    p.completed();
    // Sparse controls must not extend the hold just because sound continues.
    p.queued(t + 100'000, 78, 1);
    p.queued(t + 105'000, 547, 1);
    assert(p.change(t + 1'513'999, true) == Policy::NONE);
    assert(p.change(t + 1'514'000, true) == Policy::ONE_SLOT);
    p.connected(t + 2'000'000);
    p.queued(t + 7'000'000, 547, 1);
    assert(p.change(t + 7'000'000, true) == Policy::ONE_SLOT);
}

static void burst_window(unsigned count, unsigned age_us, Policy::Change expected) {
    Policy p;
    const uint64_t t = 0x100000000ull - 10'000;
    p.connected(t - 5'000'000);
    p.requested(t, Policy::ONE_SLOT);
    p.completed();
    for (unsigned i = 0; i < count; ++i)
        p.queued(t + 3'000 * i, 78, 1);
    assert(p.frequent_state_reports(t + age_us) == (expected == Policy::NORMAL));
    p.queued(t + age_us, 398, 1);
    assert(p.change(t + age_us, true) == expected);
    p.connected(t + age_us + 1);
    assert(!p.frequent_state_reports(t + age_us + 1));
}

int main() {
    speaker_onset();
    burst_window(3, 12'000, Policy::NONE);
    burst_window(4, 20'000, Policy::NORMAL);
    burst_window(4, 20'001, Policy::NONE);
    burst_window(5, 22'000, Policy::NORMAL); // four newest, not four oldest
    stream(500, 142, 1, false); // haptics
    stream(125, 398, 1, false);
    stream(125, 547, 2, false);
    stream(240, 398, 1, true); // single speaker frame
    stream(240, 547, 2, true); // double speaker frame
    stream(400, 547, 2, true);
    stream(500, 547, 2, true);

    Policy p;
    const uint64_t now = 0x100000000ull;
    p.connected(now - 5'000'000);
    p.completed(); // unsolicited event
    assert(p.change(now - 1, true) == Policy::NONE);
    assert(p.change(now, false) == Policy::NONE);
    assert(p.change(now, true) == Policy::ONE_SLOT);
    p.requested(now, Policy::ONE_SLOT);
    p.queued(now + 1, 78, 6); // real backlog even at low estimated demand
    assert(p.change(now + 2, true) == Policy::NONE);
    assert(p.change(now + 500'000, true) == Policy::NORMAL); // no reply
    p.requested(now + 500'000, Policy::NORMAL);
    p.completed(); // no retry storm on rejection
    assert(p.change(now + 500'001, true) == Policy::NONE);
    assert(p.change(now + 1'500'001, true) == Policy::ONE_SLOT);
    p.requested(now + 1'500'001, Policy::ONE_SLOT);
    p.completed();
    assert(p.change(now + 1'500'002, false) == Policy::NORMAL);
    p.connected(now + 1'500'003);
    assert(p.change(now + 6'500'003, false) == Policy::NONE);
    assert(p.change(now + 6'500'003, true) == Policy::ONE_SLOT);
}
