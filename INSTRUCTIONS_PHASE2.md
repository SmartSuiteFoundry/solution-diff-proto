# SmartSuite Versioning Prototype

## GOAL
The goal of phase two is to create a second mode (displayed by selecting a "Versioning" tab placed at the top of the UI) that will allow us to record versions of a set of solutions, tables and fields. A version should be a point-in-time snapshot of the structures of all selected and child entities. This version snapshot should be stored immutably, representing the exact state of the selected solution set at the point of its creation.

We will call this initial snapshot a "Package" and store it as the baseline for the set. With this baseline created, the user should be able to create a "version" of that package. When this is initiated, another snapshot of the solution hierarchy should be stored. In addition, we will generate a set of diffs between this new snapshot and the prior version. We will need to store a version number that increments with each new version created.

With this diff created, we will then allow the user to compare to a target workspace's representation of the solution(s). We'll store a snapshot of its complete configuration (along with metadata to include workspace_id, timestamp). This should in turn be compared to the "version" of the original the user is actively working with. A diff should be created and displayed to the user.

We will want to include the option to exclude certain system fields that are "known to be different" such as the created date for objects. Make this a default (but toggleable) option.

Once displayed, the user should have the ability to check an "include" option for each change. By default all changes (subject to the system field toggle previously discussed) should be checked. The user should then have the option to do two different things:

Option 1: Create a change instruction set. This will generate a written description of the changes that need to be made to the target workspace to have it match the active version.

Option 2: Automatically apply changes. We will just stub this out for now. In the future (Phase 3), the system will have the ability to automate the application of changes to the target workspace, using the SmartSuite API.

## IMPLEMENTATION RULES
We should reuse the diffing logic already generated. Once created, versions cannot be modified. New versions always increment their numeric version number to the next available.