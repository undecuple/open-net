/* SPDX-License-Identifier: MIT (see LICENSE) */
/* register_types.cpp - the extension's entry point: registers OpenNetClient, OpenNetRoom and OpenNetLockstep. */
#include "open_net_client.hpp"
#include "open_net_lockstep.hpp"
#include "open_net_room.hpp"
#include "worker.hpp"

#include <gdextension_interface.h>
#include <godot_cpp/core/class_db.hpp>
#include <godot_cpp/core/defs.hpp>
#include <godot_cpp/godot.hpp>

#ifndef _WIN32
#  include <csignal>
#endif

using namespace godot;

static void initialize_open_net(ModuleInitializationLevel level)
{
    if (level != MODULE_INITIALIZATION_LEVEL_SCENE) return;
#ifndef _WIN32
    /* The C client writes with plain send(): on POSIX a write to a connection the server closed raises SIGPIPE, which
     * would end the game. Ignore it if nothing else handles it; the write then fails and the client reports the loss. */
    struct sigaction sa;
    if (sigaction(SIGPIPE, nullptr, &sa) == 0 && sa.sa_handler == SIG_DFL) signal(SIGPIPE, SIG_IGN);
#endif
    GDREGISTER_CLASS(OpenNetClient);
    GDREGISTER_CLASS(OpenNetRoom);
    GDREGISTER_CLASS(OpenNetLockstep);
}

static void uninitialize_open_net(ModuleInitializationLevel level)
{
    if (level != MODULE_INITIALIZATION_LEVEL_SCENE) return;
    open_net::Worker::join_all();   /* connects whose owner went away: each ends within its own time limit */
}

extern "C" {
GDExtensionBool GDE_EXPORT open_net_library_init(GDExtensionInterfaceGetProcAddress get_proc_address,
                                                 GDExtensionClassLibraryPtr library,
                                                 GDExtensionInitialization* initialization)
{
    GDExtensionBinding::InitObject init(get_proc_address, library, initialization);
    init.register_initializer(initialize_open_net);
    init.register_terminator(uninitialize_open_net);
    init.set_minimum_library_initialization_level(MODULE_INITIALIZATION_LEVEL_SCENE);
    return init.init();
}
}
