# SmartSuite Manifest Prototype

## GOAL
The goal of this project is to create a functional prototype of a system that supports metadata verison tracking and manifest generation for SmartSuite. The idea is to snapshot the current state of SmartSuite's object heirarchy (solutions, tables, fields) and store that snapshot as as "version." The snapshot will contain elements for one or more solutions (which contain their own tables and fields) - the selected objects will together be called a "package." Those solution's fields may relate to other solution's fields, some of which may not be in the package.

SmartSuite currently supports the packaging and installation of these components. What is lacking is a mechanism that stores the id mappings from the original package elements to the installed package elements, as certain ids may change. Specifically for this prototype we will focus on solution ids and table ids, which change when the package is installed (those ids are Mongo ObjectIds). Field "slug" values do not change.

We will create an external service that (1) retrieves the metadata configuration of a set of solutions from the "source" workspace, and then (2) retrieves the same set of solutions - matching by label/name as we do not have ids, and (3) compares the metadata. The output should be a "change manifest" (JSON) that includes adds, changes and deletions from each of the dependent entities (solutions, tables, fields), using destination-relative diff orientation.

## DIFF ORIENTATION (REQUIRED)
All diffs must be interpreted as **Destination relative to Source**.

- `add`: exists in **Destination** and does not exist in **Source**
- `delete`: exists in **Source** and does not exist in **Destination**
- `modify`: exists in both, but differs in compared attributes
- `match`: exists in both with no compared-attribute differences

This orientation applies consistently across `solutions`, `tables`, and `fields`, and must also be reflected in exports (JSON and CSV).

## IMPLEMENTATION RULES
This system should function as an external, stand-alone service written in Go. It can use local docker to run postgres for data storage. It should have a react-based UI that displays outputs. You can determine a logical flow and user experience that supports (1) Capture and persistence of credentials (API token), (2) Selection of source and destination workspace, (3) selection of source solutions, (4) initiation of the process to retrieve data and compare the retrieved information, (5) display of the differentials.

The complete manifest for source and destination metadata should be available for display or download (in JSON or CSV formats). A UI should be constructed that allows the user to display the differentials (adds, modifications, deletions) between the source and destination system, following the destination-relative orientation above.

## SMARTSUITE API REFERENCES
Use the following sources to inform yourself about the SmartSuite API. Note that the developer documentation may not contain complete API responses for all returned data, so inspect actual outputs to determine shapes.

### Authentication
Headers must contain:
- Authorization: Token API_TOKEN
- Content-Type: application/json
- account-id: WORKSPACE_ID
- All API calls require a trailing slash (/)

### Check Auth (Can be used to determine a list of available workspaces)
GET https://app.smartsuite.com/api/v1/users/check_auth/

### Solutions
https://developers.smartsuite.com/docs/solution-data/solutions/solution-object
https://developers.smartsuite.com/docs/solution-data/solutions/get-solution

### Tables
https://developers.smartsuite.com/docs/solution-data/tables/table-object
https://developers.smartsuite.com/docs/solution-data/tables/get-table

### Fields
https://developers.smartsuite.com/docs/solution-data/fields/field-object
https://developers.smartsuite.com/docs/solution-data/fields/field-types

### Check auth results
- Note: available workspace ids in account_members.account_slug

{
    "authenticated": true,
    "user": {
        "slug": "48tgrsic",
        "tracking_id": "9f563781-a355-494a-9b8f-832364e9721e",
        "email": "peter@smartsuite.com",
        "accounts_num": 71,
        "default_account": "x8zfht5g",
        "gallery_settings": {
            "dark_mode": true
        },
        "last_change_date_password": "2022-08-24T13:25:03.721697Z",
        "has_password": true,
        "file_security": {
            "policy": "eyJjYWxsIjogWyJyZWFkIiwgImNvbnZlcnQiLCAicGljayIsICJzdG9yZSJdLCAiZXhwaXJ5IjogMTc3MDk5ODcyMi44NDU4NjR9",
            "signature": "9fcd350f65fd1cf70ba0d895ed0ae8603cb5cbb25e985de85a297f462afe0859"
        },
        "account_members": [
            {
                "account_slug": "sg6rslsu",
                "account_tracking_id": "51191a74-d88f-4c6f-bee2-e56a8e54cc11",
                "member_id": "681247b6db1048d1daccf25c",
                "banners_viewed": [
                    "home_page"
                ],
                "workspace_color": "blue",
                "visible_homepage_navigation_menu_items": [
                    "my_work"
                ],
                "hidden_homepage_navigation_menu_items": [
                    "members_directory",
                    "template_gallery"
                ],
                "hidden_homepage_content_blocks": [
                    "solution_templates"
                ],
                "homepage_card_type": null
            },
            {
                "account_slug": "s4667ds7",
                "account_tracking_id": "7300d90a-873a-4a30-920b-cffe63bdc4c3",
                "member_id": "617ef7a11faf092e6c0a3a2e",
                "banners_viewed": [
                    "my_work",
                    "activity_history",
                    "home_page"
                ],
                "workspace_color": "blue",
                "visible_homepage_navigation_menu_items": [
                    "my_work"
                ],
                "hidden_homepage_navigation_menu_items": [
                    "members_directory",
                    "template_gallery"
                ],
                "hidden_homepage_content_blocks": [
                    "solution_templates"
                ],
                "homepage_card_type": null
            }
        ],
        "language": "en",
        "timezone": "America/Chicago",
        "locale": "en-US",
        "theme": "smartsuite_primary",
        "first_name": "Peter",
        "last_name": "Novosel",
        "title": "Co-Founder",
        "linkedin": "https://linkedin.com/in/peternovosel",
        "twitter": "https://twitter.com/peternovosel",
        "facebook": "https://www.facebook.com/pnovosel",
        "instagram": "",
        "company_name": "SmartSuite",
        "department": "Product Management",
        "about_me": "Peter is a Co-Founder and CPIO of SmartSuite, overseeing product research, design and strategy focused on delivering a single platform to manage all your work. With over 30 years of B2B and Enterprise software experience Peter brings to the team a passion for innovation and delivering amazing user experiences to customers of all sizes.",
        "biography": null,
        "dob": "1970-11-01",
        "work_anniversary": "2019-03-04",
        "skills": [
            "Software as a Service (SaaS)",
            "New Product Development",
            "Executive Leadership",
            "C#",
            "python",
            "javascript"
        ],
        "hobbies": [
            "Scuba Diving"
        ],
        "certifications": [],
        "location_country": "United States",
        "location_country_code": "",
        "location_state": "Kansas",
        "location_city": "Olathe",
        "location_zip": "66062",
        "location_address": "15549 West 166th Street",
        "location_address2": "",
        "location_point": {
            "type": "Point",
            "coordinates": [
                "-94.80385869999999",
                "38.826903"
            ]
        },
        "profile_image": {
            "handle": "vZHaSuzwRGG8Mzf2OMrz",
            "metadata": {
                "container": "smart-suite-media",
                "filename": "1114_Peter-Novosel_106 (2).jpg",
                "key": "XBwDgeqToKjfKC5N1jeO_1114_Peter-Novosel_106 (2).jpg",
                "mimetype": "image/jpeg",
                "size": 1171191
            },
            "transform_options": {
                "crop": {
                    "dim": [
                        332,
                        161,
                        2302,
                        2302
                    ]
                }
            },
            "security": {
                "policy": "eyJjYWxsIjogWyJyZWFkIiwgImNvbnZlcnQiXSwgImV4cGlyeSI6IDE3NzA5OTg3MjIuODQ0OTU1LCAiaGFuZGxlIjogInZaSGFTdXp3UkdHOE16ZjJPTXJ6IiwgIm1heFNpemUiOiA1MDAwMDAwMDAwfQ==",
                "signature": "7d41a71b47119659d59895575127ab8fa00241e67af404505015596c678ffc00"
            }
        },
        "cover_image": null,
        "cover_template": 245
    }
}
