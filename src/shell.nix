{ pkgs ? import <nixpkgs> {} }:

pkgs.mkShell {
  nativeBuildInputs = with pkgs; [
    pkg-config
    gcc
  ];

  buildInputs = with pkgs; [
    go
    SDL2
    SDL2_ttf
    dejavu_fonts

    # Serveurs LSP (diagnostics et complétion)
    gopls
    clang-tools

    fontconfig

    # Noms modernes (les xorg.libX11 etc. sont dépréciés)
    libx11
    libxext
    libxrandr
    libxinerama
    libxcursor
    libxi
    libGL
  ];

  shellHook = ''
    export CGO_ENABLED=1
    export PKG_CONFIG_PATH="${pkgs.SDL2}/lib/pkgconfig:${pkgs.SDL2_ttf}/lib/pkgconfig''${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
    export LD_LIBRARY_PATH="${pkgs.SDL2}/lib:${pkgs.SDL2_ttf}/lib''${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
    export EXODIA_FONT="$(fc-match -f '%{file}' monospace)"
  '';
}