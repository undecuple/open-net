cmake_minimum_required(VERSION 3.13)
# Take the version from the repository's VERSION file when building inside the repository.
set(PSNR_VERSION 0.0.0)
if(EXISTS "${CMAKE_CURRENT_SOURCE_DIR}/../VERSION")
  file(STRINGS "${CMAKE_CURRENT_SOURCE_DIR}/../VERSION" PSNR_VERSION_TEXT LIMIT_COUNT 1)
  # project(VERSION) takes only digits and dots, so keep the leading x.y.z of e.g. 0.9.0-rc1.
  string(REGEX MATCH "^[0-9]+\\.[0-9]+\\.[0-9]+" PSNR_VERSION_MATCH "${PSNR_VERSION_TEXT}")
  if(PSNR_VERSION_MATCH)
    set(PSNR_VERSION "${PSNR_VERSION_MATCH}")
  endif()
endif()
project(psnr VERSION ${PSNR_VERSION} LANGUAGES C)

# The client needs POSIX clock calls, so keep compiler extensions on (gnu11).
add_library(psnr STATIC psnr.c psnr_app.c psnr_peer.c psnr_pair.c psnr_lockstep.c psnr_room.c)
add_library(psnr::psnr ALIAS psnr)
set_target_properties(psnr PROPERTIES C_STANDARD 11 C_EXTENSIONS ON)
target_include_directories(psnr PUBLIC
  $<BUILD_INTERFACE:${CMAKE_CURRENT_SOURCE_DIR}>
  $<INSTALL_INTERFACE:include>)

# Build-tree only. Compile the networking client with the consumer's flags.
add_library(psnr_sources INTERFACE)
add_library(psnr::sources ALIAS psnr_sources)
target_sources(psnr_sources INTERFACE "${CMAKE_CURRENT_SOURCE_DIR}/psnr.c")
target_include_directories(psnr_sources INTERFACE "${CMAKE_CURRENT_SOURCE_DIR}")
target_compile_features(psnr_sources INTERFACE c_std_11)

# Build-tree only, opt in: the pair kit on top of psnr::sources (docs/pair-kit.md).
add_library(psnr_pair_sources INTERFACE)
add_library(psnr::pair_sources ALIAS psnr_pair_sources)
target_sources(psnr_pair_sources INTERFACE "${CMAKE_CURRENT_SOURCE_DIR}/psnr_peer.c" "${CMAKE_CURRENT_SOURCE_DIR}/psnr_pair.c")
target_link_libraries(psnr_pair_sources INTERFACE psnr_sources)

# Build-tree only, opt in: the lockstep kit on top of the pair kit (docs/lockstep-kit.md).
add_library(psnr_lockstep_sources INTERFACE)
add_library(psnr::lockstep_sources ALIAS psnr_lockstep_sources)
target_sources(psnr_lockstep_sources INTERFACE "${CMAKE_CURRENT_SOURCE_DIR}/psnr_lockstep.c")
target_link_libraries(psnr_lockstep_sources INTERFACE psnr_pair_sources)

# Build-tree only, opt in: the room kit on top of psnr::sources (docs/room-kit.md). It shares psnr_peer.c with the pair kit;
# link both targets in one program and CMake adds the shared file once.
add_library(psnr_room_sources INTERFACE)
add_library(psnr::room_sources ALIAS psnr_room_sources)
target_sources(psnr_room_sources INTERFACE "${CMAKE_CURRENT_SOURCE_DIR}/psnr_peer.c" "${CMAKE_CURRENT_SOURCE_DIR}/psnr_room.c")
target_link_libraries(psnr_room_sources INTERFACE psnr_sources)

if(WIN32)
  target_link_libraries(psnr PUBLIC ws2_32)
  target_link_libraries(psnr_sources INTERFACE ws2_32)
endif()

install(TARGETS psnr EXPORT psnrTargets ARCHIVE DESTINATION lib)
install(FILES psnr.h psnr_app.h psnr_pair.h psnr_lockstep.h psnr_room.h DESTINATION include)
install(EXPORT psnrTargets NAMESPACE psnr:: DESTINATION lib/cmake/psnr)
install(FILES psnrConfig.cmake DESTINATION lib/cmake/psnr)
