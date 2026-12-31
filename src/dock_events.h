#pragma once

#include <cstdint>

constexpr uint8_t DOCK_REPORT_ID = 0xFC;

// Only complete controller samples advance the filter. No polling timer, heap,
// or USB I/O on the Bluetooth path. All access is on the polling core.
class DockEvents {
public:
    void invalidate() {
        state = Unknown;
        pending = false;
    }

    void sample(bool contact, uint32_t now_us) {
        if (state == Unknown) {
            // Connecting in the cradle is not a placement. Require a stable
            // removal before arming, and suppress that first removal too.
            state = contact ? WaitForRemoval : Ready;
            last_contact = contact;
            since = now_us;
            return;
        }
        if (contact != last_contact) {
            last_contact = contact;
            since = now_us;
            return;
        }
        const uint32_t elapsed = now_us - since;
        if (contact) {
            if (state != Ready || elapsed < 1'000'000) return;
            state = Docked;
        } else {
            if (state == Ready || elapsed < 200'000) return;
            const bool initial = state == WaitForRemoval;
            state = Ready;
            if (initial) return;
        }
        // Replace any unsent change. Sequence gaps are valid.
        ++sequence;
        pending = true;
        confirmed_at = now_us;
    }

    bool has_pending() const { return pending; }
    bool idle() const { return state == Ready && !last_contact; }

    template<class Send>
    void try_send(uint32_t now_us, uint32_t max_age_us, Send send) {
        if (!pending) return;
        if (now_us - confirmed_at >= max_age_us) {
            pending = false;
            return;
        }
        // Don't publish an old edge while a possible reversal is settling.
        if (last_contact != (state == Docked)) return;
        const uint8_t payload[7] = {
            1, uint8_t(state == Docked), 0, uint8_t(sequence), uint8_t(sequence >> 8),
            uint8_t(sequence >> 16), uint8_t(sequence >> 24)
        };
        if (send(payload, sizeof(payload))) pending = false;
    }

private:
    enum State : uint8_t { Unknown, WaitForRemoval, Ready, Docked };
    State state = Unknown;
    bool last_contact = false;
    bool pending = false;
    uint32_t since = 0;
    uint32_t confirmed_at = 0;
    uint32_t sequence = 0;
};

inline DockEvents dock_events;
