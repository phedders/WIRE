%{!?wire_version:%global wire_version 1.3.0}
%{!?wire_release:%global wire_release 1}
%{!?wire_buildarch:%global wire_buildarch x86_64}

Name:           wire
Version:        %{wire_version}
Release:        %{wire_release}%{?dist}
Summary:        Whole-system Inventory & Relationship Explorer
License:        Unspecified
URL:            https://github.com/phedders/WIRE
Source0:        wire
Source1:        wire.desktop
Source2:        wire.png
Source3:        README.md
Source4:        DEJAVU-LICENSE.txt
Source5:        wire.1.gz
BuildArch:      %{wire_buildarch}

%description
WIRE builds one directed flow map of a running Linux system: hardware bus
topology, driver modules, storage stacks, filesystems and mounts, network
interfaces and routes, TTYs, audio routing, systemd units and naming aliases.
It includes a CLI report, Bubble Tea TUI and a native Wayland/X11 desktop GUI
with no runtime dependencies beyond the Linux kernel interfaces.

%prep
# Prebuilt static binary; nothing to unpack.

%build
# Nothing to build.

%install
install -Dm0755 %{SOURCE0} %{buildroot}%{_bindir}/wire
install -Dm0644 %{SOURCE1} %{buildroot}%{_datadir}/applications/wire.desktop
install -Dm0644 %{SOURCE2} %{buildroot}%{_datadir}/icons/hicolor/256x256/apps/wire.png
install -Dm0644 %{SOURCE3} %{buildroot}%{_docdir}/wire/README.md
install -Dm0644 %{SOURCE4} %{buildroot}%{_docdir}/wire/DEJAVU-LICENSE.txt
install -Dm0644 %{SOURCE5} %{buildroot}%{_mandir}/man1/wire.1.gz

%files
%{_bindir}/wire
%{_datadir}/applications/wire.desktop
%{_datadir}/icons/hicolor/256x256/apps/wire.png
%{_docdir}/wire/README.md
%{_docdir}/wire/DEJAVU-LICENSE.txt
%{_mandir}/man1/wire.1.gz

%changelog
* Thu Jan 01 2026 WIRE contributors - %{wire_version}-%{wire_release}
- WIRE release package
