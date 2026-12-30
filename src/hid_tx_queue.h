#pragma once

#include <cstdint>
#include <cstring>

// HID interrupt OUT is produced and serviced on core 0. Keep the head in
// place until L2CAP accepts it. No callback can recursively drain this FIFO.
class HidTxQueue {
public:
    static constexpr unsigned CAPACITY = 10;
    static constexpr unsigned MAX_WIRE_SIZE = 672;
    static constexpr unsigned RETRY_US = 250;
    static constexpr unsigned MAX_FAILURES = 3;

    struct Stats {
        uint32_t full, errors, expired, failed, cancelled, sent_audio, recovered;
    } stats{};

    bool empty() const { return count == 0; }
    unsigned depth() const { return count; }

    // expires_us == 0 denotes control traffic, including 0x32 mic status
    // and volume reports. The report ID alone cannot identify audio.
    bool enqueue(const uint8_t *data, uint16_t len, uint64_t expires_us,
                 void (*checksum)(uint8_t *, size_t)) {
        if (len < 4 || len >= MAX_WIRE_SIZE) return false;
        if (count == CAPACITY) {
            ++stats.full;
            return false;
        }
        Entry &tail = at(count);
        tail.expires_us = expires_us;
        tail.len = len + 1;
        tail.data[0] = 0xa2;
        std::memcpy(tail.data + 1, data, len);
        checksum(tail.data + 1, len);
        ++count;
        return true;
    }

    // Run once per poll, after giving pending HID IN a chance to submit.
    // A busy channel consumes neither an attempt nor another stack frame.
    template<class Ready, class Send>
    void service(uint64_t now, Ready ready, Send send) {
        while (count && at(0).expires_us && now >= at(0).expires_us) {
            ++stats.expired;
            pop();
        }
        if (!count || now < retry_at_us || !ready()) return;
        const Entry &front = at(0);
        if (send(front.data, front.len) == 0) {
            if (front.expires_us) ++stats.sent_audio;
            if (failures) ++stats.recovered;
            pop();
        } else {
            ++stats.errors;
            if (++failures == MAX_FAILURES) {
                ++stats.failed;
                pop();
            } else {
                retry_at_us = now + RETRY_US;
            }
        }
    }

    // SET_INTERFACE can run with non-audio state changes still queued.
    // Compact only on reset, retaining those reports in their original order.
    void cancel_audio() {
        if (count && at(0).expires_us) reset_retry();
        unsigned keep = 0;
        for (unsigned i = 0; i < count; ++i) {
            if (at(i).expires_us) continue;
            if (keep != i) at(keep) = at(i);
            ++keep;
        }
        stats.cancelled += count - keep;
        count = keep;
    }

    void clear() {
        stats.cancelled += count;
        head = count = 0;
        reset_retry();
    }

private:
    struct Entry {
        uint64_t expires_us;
        uint16_t len;
        uint8_t data[MAX_WIRE_SIZE];
    } entries[CAPACITY];
    unsigned head = 0, count = 0, failures = 0;
    uint64_t retry_at_us = 0;

    Entry &at(unsigned i) { return entries[(head + i) % CAPACITY]; }
    void reset_retry() { failures = 0; retry_at_us = 0; }
    void pop() {
        head = (head + 1) % CAPACITY;
        --count;
        reset_retry();
    }
};
