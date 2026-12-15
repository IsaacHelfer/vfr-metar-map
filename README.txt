VFR METAR Map
=============
Install: run VFR-METAR-Map-Setup.exe. You can choose any drive and folder
(for example D:\VFR METAR Map), add a desktop shortcut, and have it open
full screen automatically when you sign in. Uninstall from Windows
Settings > Apps, or the "Uninstall" shortcut in the Start menu.

Then open "VFR METAR Map" from the Start menu or desktop. It opens a full-screen window showing every
METAR-reporting airport in the chosen state as a glowing light over the FAA
VFR sectional chart:

  green = VFR   blue = MVFR   red = IFR   magenta = LIFR
  hollow gray = no report in the last 90 minutes
  blinking = wind or gusts 25 kt or more
  white flash = thunderstorm reported

Weather refreshes every 5 minutes from aviationweather.gov. Your state and
button choices are remembered.

Controls
  State name (top left)  click and type a state name or code (e.g. "vir" or "MD"), Enter to pick
  Settings > Map       airport labels, show whole sectional
  Click an airport       raw METAR plus decoded wind, visibility, clouds; click it again to close
  Mouse wheel / drag     zoom and pan;  Home or Esc re-fits the state
  Settings (or Ctrl+,)   app version and updates
  Double-click           does nothing (zoom with the mouse wheel)
  F11                    leave or enter full screen
  Alt+F4                 quit (the background helper exits a few minutes later)

The Start menu also has "VFR METAR Map (wall display)", which opens it
locked full screen with the buttons hidden.

Optional shortcut arguments (right-click the exe > Create shortcut >
Properties > Target, add after the closing quote):
  -state VA      always open on Virginia
  -windowed      open in a window this time (Settings > Display sets the default)
  -kiosk         locked full screen with the buttons hidden (for a wall monitor)

Needs the Microsoft Edge WebView2 Runtime (built into Windows 10/11) and an
internet connection.
Windows may show "Windows protected your PC" the first time because the exe
isn't code-signed: click "More info" then "Run anyway".

To start it automatically at login, put a shortcut to it in the folder that
opens when you press Win+R and type  shell:startup
