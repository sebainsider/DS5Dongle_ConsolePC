#pragma once

#include <cstdint>

// Short ACL packets let the controller return input between audio fragments.
// Sustained output can exceed that link's capacity, especially when a game
// sends frequent state reports as well as speaker audio.
class AclPacketPolicy {
public:
    enum Change { NONE, ONE_SLOT, NORMAL };

    void connected(uint64_t now_us) {
        *this = {};
        // Stay out of the way of authentication and HID setup.
        wait_until_us = now_us + 5'000'000;
    }

    void queued(uint64_t now_us, uint16_t len, uint16_t depth) {
        // A 3-DH1 carries 83 bytes. Include HIDP (1) and L2CAP (4).
        // Budget 1.25 ms per exchange plus 50 us for retries and scans.
        // One 547-byte speaker report costs 9.1 ms every 21.3 ms.
        const unsigned slots = (len + 5u + 82u) / 83u;
        if (finish_us < now_us) finish_us = now_us;
        finish_us += slots * 1300u;
        if (finish_us > now_us + 20'000) finish_us = now_us + 20'000;

        // The FIFO cannot see packets already handed to the radio. At
        // 400 state updates/s a Double speaker report plus eight updates
        // costs 19.5 ms per 21.3 ms, even before radio stalls. Audio can
        // expire in 10.7 ms while the nominal backlog stays below 13 ms.
        // Remember four small reports over roughly one Double period.
        // The 398/547-byte speaker reports need 5/7 slots, haptics only 2.
        if (slots == 1) {
            recent_state_us[next_state] = now_us;
            next_state = (next_state + 1) % STATE_COUNT;
        }
        const bool mixed_load = slots >= 5 && frequent_state_reports(now_us);

        // Leave four entries in the ten-report FIFO for the change to
        // take effect. Keep estimating one-slot demand while using longer
        // packets so the faster drain doesn't immediately undo the change.
        if (mixed_load || finish_us > now_us + 13'000 || depth >= 6)
            normal_until_us = now_us + 1'500'000;
    }

    bool frequent_state_reports(uint64_t now_us) const {
        const uint64_t oldest = recent_state_us[next_state];
        return oldest && now_us - oldest <= 20'000;
    }

    Change change(uint64_t now_us, bool realtime) const {
        if (now_us < wait_until_us) return NONE;
        const bool want_short = realtime && now_us >= normal_until_us;
        if (want_short == short_requested) return NONE;
        return want_short ? ONE_SLOT : NORMAL;
    }

    // Request once per transition, including when the controller rejects
    // a change. A missing completion must not block a later transition.
    void requested(uint64_t now_us, Change change) {
        short_requested = change == ONE_SLOT;
        pending = true;
        wait_until_us = now_us + 500'000;
    }

    void completed() {
        if (!pending) return; // unsolicited changes during link setup
        pending = false;
        wait_until_us = 0;
    }

private:
    static constexpr unsigned STATE_COUNT = 4;
    uint64_t recent_state_us[STATE_COUNT]{};
    unsigned next_state = 0;
    uint64_t finish_us = 0;
    uint64_t normal_until_us = 0;
    uint64_t wait_until_us = 0;
    bool pending = false;
    bool short_requested = false;
};
