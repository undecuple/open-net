// SPDX-License-Identifier: MIT
#include "host.hpp"
#include <algorithm>
#include <cmath>
#include <cstdio>

namespace sample {

static Button button(int id)
{
    switch (id) {
    case SDL_CONTROLLER_BUTTON_START: return Button::toggle;
    case SDL_CONTROLLER_BUTTON_DPAD_UP: return Button::up;
    case SDL_CONTROLLER_BUTTON_DPAD_DOWN: return Button::down;
    case SDL_CONTROLLER_BUTTON_DPAD_LEFT: return Button::left;
    case SDL_CONTROLLER_BUTTON_DPAD_RIGHT: return Button::right;
    case SDL_CONTROLLER_BUTTON_A: return Button::accept;
    case SDL_CONTROLLER_BUTTON_B: return Button::back;
    case SDL_CONTROLLER_BUTTON_X: return Button::erase;
    default: return Button::count;
    }
}

static Button key(SDL_Keycode id)
{
    switch (id) {
    case SDLK_TAB: return Button::toggle;
    case SDLK_UP: return Button::up;
    case SDLK_DOWN: return Button::down;
    case SDLK_LEFT: return Button::left;
    case SDLK_RIGHT: return Button::right;
    case SDLK_RETURN: return Button::accept;
    case SDLK_ESCAPE: return Button::back;
    case SDLK_BACKSPACE: return Button::erase;
    default: return Button::count;
    }
}

Host::~Host() { if (pad) SDL_GameControllerClose(pad); }

void Host::connect(int index)
{
    if (!pad && SDL_IsGameController(index)) pad = SDL_GameControllerOpen(index);
}

void Host::disconnect()
{
    if (pad) SDL_GameControllerClose(pad);
    pad = nullptr;
    overlay.reset_input();
    horizontal = vertical = 0;
}

void Host::poll()
{
    SDL_Event ev{};
    while (SDL_PollEvent(&ev)) {
        if (ev.type == SDL_QUIT) running = false;
        if (ev.type == SDL_WINDOWEVENT && ev.window.event == SDL_WINDOWEVENT_FOCUS_LOST) {
            overlay.reset_input();
            horizontal = vertical = 0;
        }
        if (ev.type == SDL_KEYDOWN || ev.type == SDL_KEYUP) {
            const bool down = ev.type == SDL_KEYDOWN;
            if (!ev.key.repeat && overlay.input(key(ev.key.keysym.sym), down, InputSource::keyboard))
                ++(down ? key_presses : key_releases);
        }
        if (ev.type == SDL_CONTROLLERDEVICEADDED) connect(ev.cdevice.which);
        if (!pad) continue;
        const auto device = SDL_JoystickInstanceID(SDL_GameControllerGetJoystick(pad));
        if (ev.type == SDL_CONTROLLERDEVICEREMOVED && ev.cdevice.which == device) {
            disconnect();
        } else if ((ev.type == SDL_CONTROLLERBUTTONDOWN || ev.type == SDL_CONTROLLERBUTTONUP) &&
                   ev.cbutton.which == device) {
            const bool down = ev.type == SDL_CONTROLLERBUTTONDOWN;
            if (overlay.input(button(ev.cbutton.button), down)) ++(down ? presses : releases);
        } else if (ev.type == SDL_CONTROLLERAXISMOTION && ev.caxis.which == device &&
                   (ev.caxis.axis == SDL_CONTROLLER_AXIS_LEFTX || ev.caxis.axis == SDL_CONTROLLER_AXIS_LEFTY)) {
            const bool x = ev.caxis.axis == SDL_CONTROLLER_AXIS_LEFTX;
            const auto low = x ? Button::left : Button::up;
            const auto high = x ? Button::right : Button::down;
            int& held = x ? horizontal : vertical;
            const int v = ev.caxis.value;
            const int next = v < -16000 ? -1 : v > 16000 ? 1 : std::abs(v) < 8000 ? 0 : held;
            if (held == next) continue;
            if (held) overlay.input(held < 0 ? low : high, false, InputSource::stick);
            if (next && overlay.input(next < 0 ? low : high, true, InputSource::stick)) ++axes;
            held = next;
        }
    }
}

// A fixed scene behind the menu makes transparency and game restoration visible.
static void backdrop(SDL_Renderer* r, int w, int h)
{
    for (int y = 0; y < h; ++y) {
        int t = y * 100 / h;
        SDL_SetRenderDrawColor(r, 35 + t * 2, 32 + t, 62 + t, 255);
        SDL_RenderDrawLine(r, 0, y, w, y);
    }
    SDL_SetRenderDrawColor(r, 255, 225, 195, 255);
    for (int i = 0; i < 126; ++i)
        SDL_RenderDrawPoint(r, (i * 881 + 29) % w, (i * i * 17 + 43) % (h / 2 + 1));
    int radius = h / 12;
    for (int i = -radius; i <= radius; ++i) {
        int dx = int(std::sqrt(radius * radius - i * i));
        SDL_RenderDrawLine(r, w / 6 - dx, h / 3 + i, w / 6 + dx, h / 3 + i);
    }
    for (int layer = 0; layer < 3; ++layer) {
        SDL_SetRenderDrawColor(r, 98 - 35 * layer, 69 - 21 * layer, 115 - 32 * layer, 255);
        for (int x = 0; x < w; ++x) {
            double t = (x * 16.0 / w) + 3 * layer;
            double y = .54 + .13 * layer + .058 * std::cos(t) + .026 * std::sin(t * 3) + .01 * std::cos(t * 9);
            SDL_RenderDrawLine(r, x, int(h * y), x, h);
        }
    }
}

void Host::frame(SDL_Surface* readback)
{
    int w{}, h{};
    SDL_GetRendererOutputSize(renderer, &w, &h);
    if (w <= 0 || h <= 0) return;
    if (context.GetDimensions() != Rml::Vector2i(w, h)) {
        context.SetDimensions({w, h});
        context.SetDensityIndependentPixelRatio(std::min(w / 600.f, h / 600.f));
    }
    context.Update();
    backend.BeginFrame();
    backdrop(renderer, w, h);
    context.Render();
    backend.EndFrame();
    if (readback && (w != readback->w || h != readback->h ||
        SDL_RenderReadPixels(renderer, nullptr, SDL_PIXELFORMAT_RGBA32, readback->pixels, readback->pitch)))
        throw std::runtime_error("Framebuffer readback failed");
    SDL_RenderPresent(renderer);
}

static void run(SDL_Window* window, SDL_Renderer* renderer, RenderInterface_SDL& backend,
                const char* name, const std::string& fonts)
{
    if (!Rml::LoadFontFace(fonts + "/DejaVuSans.ttf") || !Rml::LoadFontFace(fonts + "/DejaVuSans-Bold.ttf"))
        throw std::runtime_error("Cannot load both DejaVu Sans fonts");
    auto* context = Rml::CreateContext("sample", {1, 1});
    if (!context) throw std::runtime_error("Cannot create RmlUi context");
    auto* game = context->LoadDocumentFromMemory("<rml><head><title>Game</title></head><body id=\"game\"></body></rml>");
    if (!game) throw std::runtime_error("Cannot load sample game document");
    game->Show(Rml::ModalFlag::None, Rml::FocusFlag::Document);
    RoomOverlay overlay(*context, "room.rml");
    if (!overlay.ready()) throw std::runtime_error("Run from the directory containing room.rml and room.rcss");
    Host host{window, renderer, backend, *context, overlay};
    if (!std::strcmp(name, "--test")) {
        test(host);
        return;
    }
    Game player(name);
    overlay.show(true);
    while (host.running) {
        host.poll();
        if (auto command = overlay.take_command()) player.apply(*command);
        player.tick();
        overlay.publish(player.state());
        host.frame();
        SDL_Delay(16);
    }
}
} // namespace sample

int main(int argc, char** argv)
{
    SDL_SetMainReady();
    if (SDL_Init(SDL_INIT_VIDEO | SDL_INIT_GAMECONTROLLER)) {
        std::fprintf(stderr, "SDL init failed: %s\n", SDL_GetError());
        return 1;
    }
    int result = 1;
    SDL_Window* window = SDL_CreateWindow("open-net rooms", SDL_WINDOWPOS_CENTERED, SDL_WINDOWPOS_CENTERED,
        1280, 720, SDL_WINDOW_RESIZABLE);
    SDL_Renderer* renderer = window ? SDL_CreateRenderer(window, -1, SDL_RENDERER_ACCELERATED) : nullptr;
    if (renderer) {
        SDL_SetWindowMinimumSize(window, 480, 360);
        Rml::SystemInterface system;
        RenderInterface_SDL backend(renderer);
        Rml::SetSystemInterface(&system);
        Rml::SetRenderInterface(&backend);
        if (Rml::Initialise()) {
            try {
                sample::run(window, renderer, backend, argc > 1 ? argv[1] : "PlayerOne",
                    argc > 2 ? argv[2] : "/usr/share/fonts/truetype/dejavu");
                result = 0;
            } catch (const std::exception& e) {
                std::fprintf(stderr, "%s\n", e.what());
            }
            Rml::Shutdown();
        }
    } else std::fprintf(stderr, "SDL renderer failed: %s\n", SDL_GetError());
    if (renderer) SDL_DestroyRenderer(renderer);
    if (window) SDL_DestroyWindow(window);
    SDL_Quit();
    return result;
}
