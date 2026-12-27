# Individual shortcut reset

Each of the four existing live device-local Phara shortcuts has a reset action disabled when the binding already matches its default. Reset uses the same canonical registered definitions and latest stored full-assignment conflict check as a manual edit. If another action in the same context holds the default, nothing changes and the existing conflict message is displayed. Other bindings and other actor/origin/native partitions are untouched. Existing reset-all and import/export stay unchanged; no new native, operating system or editor binding is registered.

Unit tests cover conflict, latest peer preference preservation and actor isolation; hosted shared editor proves live remapping/reset on the same mounted document and keyboard behavior, and service launcher checks same-partition peer updates without clearing another binding.
