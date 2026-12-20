/* SPDX-License-Identifier: MIT (see LICENSE) */
/*
 * worker.hpp - one blocking C client call on a thread of its own, so the game's main thread never waits for it.
 *
 * The C client has no non-blocking connect: psnr_connect_timeout (and psnr_auth, psnr_set_compat_key, and the room kit's
 * first step) wait for the network. The extension runs those on a Worker and hands the result back to the main thread in
 * poll(). The C objects are never used by two threads at once: the worker owns them until poll() collects it.
 *
 * The work function touches no Godot type (no String, Variant or Object): it reads and writes plain C++ data only.
 */
#ifndef OPEN_NET_WORKER_HPP
#define OPEN_NET_WORKER_HPP

#include <functional>
#include <memory>
#include <mutex>
#include <thread>

namespace open_net {

class Worker {
public:
    Worker() = default;
    Worker(const Worker&) = delete;
    Worker& operator=(const Worker&) = delete;
    ~Worker() { abandon(); }

    /* Runs work on a new thread. discard frees what work produced if the owner goes away before collecting it; it runs
     * on whichever thread is last (the worker, or the owner in abandon). Only one job at a time. */
    void start(std::function<void()> work, std::function<void()> discard);

    /* A job was started and not yet collected or abandoned. */
    bool busy() const { return st_ != nullptr; }

    /* The job's work has returned: call collect() and read its result. */
    bool finished() const;

    /* Joins the finished thread (it has already returned, so this does not wait). */
    void collect();

    /* The owner is going away. A finished job is discarded now; a running one is discarded by its own thread when it
     * returns, and the thread is joined when the extension unloads (join_all). */
    void abandon();

    /* At extension unload: waits for every abandoned worker. Each waits at most its own call's time limit. */
    static void join_all();

private:
    struct State {
        std::mutex mu;
        bool done = false;
        bool abandoned = false;
        std::function<void()> discard;
    };
    std::shared_ptr<State> st_;
    std::thread thread_;
};

} // namespace open_net

#endif
