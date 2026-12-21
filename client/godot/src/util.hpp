/* SPDX-License-Identifier: MIT (see LICENSE) */
/* util.hpp - small conversions between the C client's bytes and Godot's types. */
#ifndef OPEN_NET_UTIL_HPP
#define OPEN_NET_UTIL_HPP

#include <godot_cpp/variant/packed_byte_array.hpp>
#include <godot_cpp/variant/string.hpp>

#include <cstdint>
#include <cstring>

extern "C" {
#include "psnr.h"
}

namespace open_net {

inline godot::PackedByteArray bytes(const uint8_t* p, size_t n)
{
    godot::PackedByteArray a;
    if (n == 0) return a;
    a.resize(static_cast<int64_t>(n));
    std::memcpy(a.ptrw(), p, n);
    return a;
}

/* Names and texts from the network: read as UTF-8 (the C client already replaced bytes it does not print in names). */
inline godot::String utf8(const char* p, size_t n)
{
    return godot::String::utf8(p, static_cast<int64_t>(n));
}

inline godot::String utf8(const char* s)
{
    return godot::String::utf8(s, static_cast<int64_t>(std::strlen(s)));
}

/* The public open-net server that games may preset (shown to the player, changeable, and contacted only once the game
 * calls a connect). The port is the C client's default, PSNR_DEFAULT_PORT. */
constexpr const char* PUBLIC_HOST = "play.undecuple.com";

/* Why a connection was lost (psnr_dead_reason). */
inline const char* dead_text(int reason)
{
    switch (reason) {
    case PSNR_DEAD_NONE:         return "the connection is up";
    case PSNR_DEAD_PEER_CLOSED:  return "the server closed the connection";
    case PSNR_DEAD_IO_ERROR:     return "the connection to the server failed";
    case PSNR_DEAD_NOMEM:        return "out of memory";
    case PSNR_DEAD_SEND_TIMEOUT: return "the server stopped taking data";
    case PSNR_DEAD_QUEUE_FULL:   return "too many unread messages from the server";
    default:                     return "the connection was lost";
    }
}

} // namespace open_net

#endif
