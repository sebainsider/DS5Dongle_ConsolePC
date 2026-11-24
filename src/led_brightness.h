//
// Global DualSense LED brightness control (Lightbar RGB scaling + Player LEDs).
//

#pragma once

#include <cstdint>

struct SetStateData;

enum LedBrightnessMode : uint8_t {
    LED_BRIGHTNESS_BRIGHT = 0, // 100% (default, passthrough)
    LED_BRIGHTNESS_MEDIUM = 1, // ~40% RGB PWM, LightBrightness::Mid
    LED_BRIGHTNESS_DIM    = 2, // ~12% RGB PWM, LightBrightness::Dim
    LED_BRIGHTNESS_OFF    = 3, // 0% RGB, Player LEDs cleared
    LED_BRIGHTNESS_MAX    = LED_BRIGHTNESS_OFF,
};

// Scale a single RGB channel according to the brightness mode.
// Non-zero channels stay >= 1 in MEDIUM/DIM so faint colors keep their hue.
uint8_t led_brightness_scale_channel(uint8_t value, uint8_t mode);

// Reset cached host LED state (call on BT disconnect or before a new link).
void led_brightness_reset();

// Cache unscaled host RGB/player-indicator fields from an outgoing SetStateData
// report and apply the configured brightness mode in place.
// Set force_apply=true on initial controller setup so LightBrightness and OFF
// state are always applied even if the report didn't set player indicators.
void led_brightness_filter(SetStateData &state, uint8_t mode, bool force_apply = false);

// Populate a SetStateData update to apply a new brightness mode immediately to
// the connected controller, re-scaling any cached host RGB and restoring or
// clearing Player LEDs.
void led_brightness_build_update(SetStateData &state, uint8_t mode);
