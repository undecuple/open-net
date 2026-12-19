// SPDX-License-Identifier: MIT
#pragma once

#include "game.hpp"
#include <RmlUi/Core.h>
#include <RmlUi_Renderer_SDL.h>
#include <SDL.h>
#include <SDL_image.h>

namespace sample {

struct Host {
    SDL_Window* window;
    SDL_Renderer* renderer;
    RenderInterface_SDL& backend;
    Rml::Context& context;
    RoomOverlay& overlay;
    SDL_GameController* pad{};
    int horizontal{}, vertical{};
    int presses{}, releases{}, axes{}, key_presses{}, key_releases{};
    bool running{true};

    ~Host();
    void poll();
    void frame(SDL_Surface* readback = nullptr);
    void connect(int index);
    void disconnect();
};

void test(Host& host);

} // namespace sample
