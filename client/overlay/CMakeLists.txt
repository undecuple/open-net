# Add this subdirectory only in hosts that already supply RmlUi.
cmake_minimum_required(VERSION 3.16)
if(NOT TARGET RmlUi::Core)
  message(FATAL_ERROR "Provide RmlUi::Core before adding the open-net room overlay")
endif()
add_library(open_net_room_overlay STATIC room_overlay.cpp)
add_library(open_net::room_overlay ALIAS open_net_room_overlay)
target_compile_features(open_net_room_overlay PUBLIC cxx_std_17)
target_include_directories(open_net_room_overlay PUBLIC
    "${CMAKE_CURRENT_SOURCE_DIR}" "${CMAKE_CURRENT_SOURCE_DIR}/..")
target_link_libraries(open_net_room_overlay PUBLIC RmlUi::Core)
