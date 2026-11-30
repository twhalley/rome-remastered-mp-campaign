# Playing a multiplayer campaign

For two or more players, each with their own copy of Total War: ROME REMASTERED (patch 2.0.5). One player is the host.

## What everyone needs

1. **The mod.** Unzip `mp-campaign-mod.zip` so that the `mp-campaign` folder sits in the game's local mods folder:
   - Linux: `~/.local/share/feral-interactive/Total War ROME REMASTERED/Mods/My Mods/`
   - Windows (not yet checked): `%LOCALAPPDATA%\Feral Interactive\Total War ROME REMASTERED\Mods\My Mods\`
   - Linux only: the game reads this folder through a lower-case name. In the `Mods` folder run `ln -s "My Mods" "my mods"` once.
2. **The helper** for your system (`mpc-helper-…`), anywhere you like.
3. **The relay address** and, for everyone but the host, the **room code**. The host gives you both.

In the game's launcher, open the Mod Manager and tick "Multiplayer Campaign". Leave other campaign mods off.

## Starting

**Host**

1. Start the helper with your own faction:
   ```
   mpc-helper host -relay http://RELAY:8643 -me gauls -name Tom
   ```
   It prints a room code. Send it to the other players and wait until the helper lists everyone under "players in the room". The label and the status page also show who has the game open: start the campaign once nobody is marked "not in the game", so that everyone is at the keyboard.
2. In the game choose **New Game**, then **Multiplayer Campaign**, and start it. The Julii are the only choice on that screen whoever you are playing.
3. The game already knows who is playing and starts with no questions.
4. If nobody plays the Julii, press End Turn once more. The game moves on to the first human faction.

If the helper could not find the mod folder, or fewer than two players had joined, the game asks who is playing instead: groups of factions first, then the factions in each group you said Yes to. The map stays hidden until you have finished.

**Everyone else**

```
mpc-helper join -relay http://RELAY:8643 -room CODE -me germans -name Anna
```

Join before the host starts the campaign. After the first turn has been sent, the list of players is fixed.

Next time, `mpc-helper` with nothing after it carries on with the same room and faction.

Faction names for `-me`: `romans_julii`, `romans_brutii`, `romans_scipii`, `macedon`, `egypt`, `seleucid`, `carthage`, `parthia`, `pontus`, `gauls`, `germans`, `britons`, `armenia`, `dacia`, `greek_cities`, `numidia`, `scythia`, `spain`, `thrace`.

Add `-overlay` to either command for a small label over the game showing who is in the room, whose turn it is and whether you are connected (Windows and Linux). The same facts are on a page at <http://127.0.0.1:8644> while the helper runs.

## Each turn

**With the helper (the usual way)**

1. Play your turn and press **End Turn**. The helper sends it on within a few seconds.
2. Leave the game open and in front. Your screen shows the map's edge while the next player plays on their own machine.
3. When their turn arrives, the helper loads it for you (the game's quick load, Ctrl+L) and presses End Turn for the player before you. The computer factions then move as usual, and you can watch them. If one makes you a diplomatic offer, answer it.
4. The map opens on your faction: play.

There are no questions to answer. The helper presses keys only while the game is the window in front; if you were in another window, switch back and it carries on. It uses the game's quick save slot, so do not keep a quick save of your own.

Joining a campaign from the main menu (your first turn, or after restarting the game): wait for the helper to say "YOUR TURN", then choose **Continue**. The helper does the rest.

On Linux this needs `xdotool` installed. Start the helper with `-auto=false` to do it by hand instead.

**By hand (no helper, or `-auto=false`)**

1. When it is your turn, choose Load Game (from the pause menu or the main menu) and load the save the helper names (it starts with "MP Autosave").
2. The map is hidden and a message asks whether you are the previous player. Answer **No**.
3. Press **End Turn**. The computer factions before you take their turns.
4. A "your turn" message arrives with the map still hidden. Answer **Yes** and play.
5. When you have finished, press **End Turn**.

## Good to know

- Your taxes are set automatically each turn. Building and recruitment are yours.
- On your own turn you fight battles as usual. Two players cannot command in the same battle: if you attack another player's army, the computer leads theirs. If a computer faction attacks a player who is not at the keyboard, the game resolves it automatically.
- The hidden map is a courtesy, not a lock: the minimap and the lists still show a little. Play with people you trust.
- Without the helper you can pass saves by hand: send the newest `save_Autosave … End.sav` from your saves folder to the next player.
- If the game is not in English, the helper will not recognise the autosave names. Start it with `-autosave-regex` and a pattern that matches your language's end-of-turn autosave.
