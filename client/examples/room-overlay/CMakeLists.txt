cmake_minimum_required(VERSION 3.18)
project(room_overlay_demo LANGUAGES C CXX)

set(RMLUI_SOURCE_DIR "" CACHE PATH "Path to the RmlUi 6.3 source checkout")
if(NOT EXISTS "${RMLUI_SOURCE_DIR}/Backends/RmlUi_Renderer_SDL.cpp")
  message(FATAL_ERROR "Set RMLUI_SOURCE_DIR to a RmlUi 6.3 checkout")
endif()
find_package(SDL2 2.24 CONFIG REQUIRED)
find_package(SDL2_image CONFIG REQUIRED)
find_package(Threads REQUIRED)
add_subdirectory("${RMLUI_SOURCE_DIR}" rmlui EXCLUDE_FROM_ALL)
add_subdirectory(../.. client EXCLUDE_FROM_ALL)
add_subdirectory(../../overlay overlay EXCLUDE_FROM_ALL)

add_executable(room-overlay main.cpp tests.cpp "${RMLUI_SOURCE_DIR}/Backends/RmlUi_Renderer_SDL.cpp")
target_include_directories(room-overlay PRIVATE "${RMLUI_SOURCE_DIR}/Backends")
target_compile_definitions(room-overlay PRIVATE RMLUI_SDL_VERSION_MAJOR=2 SDL_MAIN_HANDLED)
target_link_libraries(room-overlay PRIVATE open_net::room_overlay psnr::psnr
    SDL2::SDL2 SDL2_image::SDL2_image Threads::Threads)

foreach(asset room.rml room.rcss)
  configure_file("../../overlay/${asset}" "${asset}" COPYONLY)
endforeach()
