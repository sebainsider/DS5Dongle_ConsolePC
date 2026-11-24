//
// Global DualSense LED brightness control (Lightbar RGB scaling + Player LEDs).
//

#include "led_brightness.h"

#include "utils.h"

namespace {

// Perceptually spaced PWM scales (LED brightness is roughly gamma ~2.2):
//   BRIGHT: 255/255 (100%)
//   MEDIUM: 102/255 (~40% PWM, ~65% perceived)
//   DIM:     30/255 (~12% PWM, ~35% perceived)
//   OFF:      0/255 (0%)
constexpr uint8_t SCALE_MEDIUM = 102;
constexpr uint8_t SCALE_DIM = 30;

bool cached_led_valid = false;
uint8_t cached_led_r = 0;
uint8_t cached_led_g = 0;
uint8_t cached_led_b = 0;

bool cached_player_valid = false;
uint8_t cached_player_mask = 0;
uint8_t cached_player_fade = 0;

LightBrightness::LightBrightness to_player_brightness(uint8_t mode) {
    switch (mode) {
        case LED_BRIGHTNESS_MEDIUM:
            return LightBrightness::Mid;
        case LED_BRIGHTNESS_DIM:
        case LED_BRIGHTNESS_OFF:
            return LightBrightness::Dim;
        case LED_BRIGHTNESS_BRIGHT:
        default:
            return LightBrightness::Bright;
    }
}

void clear_player_lights(SetStateData &state) {
    state.PlayerLight1 = 0;
    state.PlayerLight2 = 0;
    state.PlayerLight3 = 0;
    state.PlayerLight4 = 0;
    state.PlayerLight5 = 0;
}

void apply_player_mask(SetStateData &state, uint8_t mask, uint8_t fade) {
    state.PlayerLight1 = (mask >> 0) & 1;
    state.PlayerLight2 = (mask >> 1) & 1;
    state.PlayerLight3 = (mask >> 2) & 1;
    state.PlayerLight4 = (mask >> 3) & 1;
    state.PlayerLight5 = (mask >> 4) & 1;
    state.PlayerLightFade = fade & 1;
}

}  // namespace

uint8_t led_brightness_scale_channel(uint8_t value, uint8_t mode) {
    if (value == 0 || mode == LED_BRIGHTNESS_BRIGHT) {
        return value;
    }
    if (mode == LED_BRIGHTNESS_OFF) {
        return 0;
    }
    const uint8_t scale = (mode == LED_BRIGHTNESS_MEDIUM) ? SCALE_MEDIUM : SCALE_DIM;
    const uint8_t scaled = static_cast<uint8_t>((static_cast<uint16_t>(value) * scale + 127) / 255);
    return scaled == 0 ? 1 : scaled;
}

void led_brightness_reset() {
    cached_led_valid = false;
    cached_led_r = 0;
    cached_led_g = 0;
    cached_led_b = 0;
    cached_player_valid = false;
    cached_player_mask = 0;
    cached_player_fade = 0;
}

void led_brightness_filter(SetStateData &state, uint8_t mode, bool force_apply) {
    if (mode > LED_BRIGHTNESS_MAX) {
        mode = LED_BRIGHTNESS_BRIGHT;
    }

    if (state.AllowLedColor) {
        cached_led_valid = true;
        cached_led_r = state.LedRed;
        cached_led_g = state.LedGreen;
        cached_led_b = state.LedBlue;

        state.LedRed = led_brightness_scale_channel(state.LedRed, mode);
        state.LedGreen = led_brightness_scale_channel(state.LedGreen, mode);
        state.LedBlue = led_brightness_scale_channel(state.LedBlue, mode);
    }

    if (state.AllowPlayerIndicators) {
        cached_player_valid = true;
        cached_player_mask =
            static_cast<uint8_t>((state.PlayerLight1 << 0) |
                                 (state.PlayerLight2 << 1) |
                                 (state.PlayerLight3 << 2) |
                                 (state.PlayerLight4 << 3) |
                                 (state.PlayerLight5 << 4));
        cached_player_fade = state.PlayerLightFade;
    }

    if (mode == LED_BRIGHTNESS_BRIGHT) {
        if (force_apply) {
            state.AllowLightBrightnessChange = 1;
            state.LightBrightness = LightBrightness::Bright;
        }
        return;
    }

    if (force_apply || state.AllowLightBrightnessChange || state.AllowPlayerIndicators || state.ResetLights) {
        state.AllowLightBrightnessChange = 1;
        state.LightBrightness = to_player_brightness(mode);
    }

    if (mode == LED_BRIGHTNESS_OFF && (force_apply || state.AllowPlayerIndicators || state.ResetLights)) {
        state.AllowPlayerIndicators = 1;
        clear_player_lights(state);
    }
}

void led_brightness_build_update(SetStateData &state, uint8_t mode) {
    if (mode > LED_BRIGHTNESS_MAX) {
        mode = LED_BRIGHTNESS_BRIGHT;
    }

    state.AllowLightBrightnessChange = 1;
    state.LightBrightness = to_player_brightness(mode);

    if (cached_led_valid) {
        state.AllowLedColor = 1;
        state.LedRed = led_brightness_scale_channel(cached_led_r, mode);
        state.LedGreen = led_brightness_scale_channel(cached_led_g, mode);
        state.LedBlue = led_brightness_scale_channel(cached_led_b, mode);
    }

    if (mode == LED_BRIGHTNESS_OFF) {
        state.AllowPlayerIndicators = 1;
        clear_player_lights(state);
    } else if (cached_player_valid) {
        state.AllowPlayerIndicators = 1;
        apply_player_mask(state, cached_player_mask, cached_player_fade);
    }
}
