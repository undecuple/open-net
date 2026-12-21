# SPDX-License-Identifier: MIT (see LICENSE)
# libpathcut.so, the test-only LD_PRELOAD library that cuts the direct UDP path (README.md). Linux with glibc.
#   make                              build ./libpathcut.so
#   make LIB=/some/dir/libpathcut.so  build it elsewhere (client/godot/tests/run.sh does)
CC     ?= cc
CFLAGS ?= -O2
LIB    ?= libpathcut.so

all: $(LIB)

$(LIB): pathcut.c
	$(CC) -shared -fPIC -Wall -Wextra $(CFLAGS) -o $@ pathcut.c -ldl

clean:
	rm -f libpathcut.so

.PHONY: all clean
