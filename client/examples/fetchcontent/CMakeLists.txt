# SPDX-License-Identifier: MIT
cmake_minimum_required(VERSION 3.28) # FetchContent EXCLUDE_FROM_ALL
project(psnr_example LANGUAGES C)
include(FetchContent)

# Use a local checkout offline, or fetch a reviewed commit containing psnr::sources.
if(NOT FETCHCONTENT_SOURCE_DIR_OPEN_NET)
  string(LENGTH "${OPEN_NET_REVISION}" revision_length)
  if(NOT revision_length EQUAL 40 OR NOT OPEN_NET_REVISION MATCHES "^[0-9a-fA-F]+$")
    message(FATAL_ERROR "Set OPEN_NET_REVISION to a full commit SHA or FETCHCONTENT_SOURCE_DIR_OPEN_NET to a checkout.")
  endif()
endif()

FetchContent_Declare(open_net
  GIT_REPOSITORY https://github.com/undecuple/open-net.git
  GIT_TAG "${OPEN_NET_REVISION}"
  SOURCE_SUBDIR client
  EXCLUDE_FROM_ALL)
FetchContent_MakeAvailable(open_net)

add_executable(psnr_minimal "${open_net_SOURCE_DIR}/client/examples/minimal.c")
set_target_properties(psnr_minimal PROPERTIES C_EXTENSIONS ON)
target_link_libraries(psnr_minimal PRIVATE psnr::sources)
