/* SPDX-License-Identifier: MIT (see LICENSE) */
#include "worker.hpp"

#include <utility>
#include <vector>

namespace open_net {

namespace {
/* Threads of jobs whose owner went away before they finished. */
std::mutex g_orphans_mu;
std::vector<std::thread> g_orphans;
} // namespace

void Worker::start(std::function<void()> work, std::function<void()> discard)
{
    abandon();
    auto st = std::make_shared<State>();
    st->discard = std::move(discard);
    st_ = st;
    thread_ = std::thread([st, work = std::move(work)]() {
        work();
        std::function<void()> drop;
        {
            std::lock_guard<std::mutex> lock(st->mu);
            st->done = true;
            if (st->abandoned) drop = std::move(st->discard);
        }
        if (drop) drop();
    });
}

bool Worker::finished() const
{
    if (!st_) return false;
    std::lock_guard<std::mutex> lock(st_->mu);
    return st_->done;
}

void Worker::collect()
{
    if (!st_) return;
    if (thread_.joinable()) thread_.join();
    st_.reset();
}

void Worker::abandon()
{
    if (!st_) return;
    bool done;
    {
        std::lock_guard<std::mutex> lock(st_->mu);
        done = st_->done;
        if (!done) st_->abandoned = true;
    }
    if (done) {
        if (thread_.joinable()) thread_.join();
        if (st_->discard) st_->discard();
    } else {
        std::lock_guard<std::mutex> lock(g_orphans_mu);
        g_orphans.push_back(std::move(thread_));
    }
    st_.reset();
}

void Worker::join_all()
{
    std::vector<std::thread> threads;
    {
        std::lock_guard<std::mutex> lock(g_orphans_mu);
        threads.swap(g_orphans);
    }
    for (auto& t : threads) {
        if (t.joinable()) t.join();
    }
}

} // namespace open_net
