# GraniteDB Licensing

GraniteDB is developed by **Relspeek** and consists of three repositories, all distributed
under the same **dual-licensing** model:

| Repository | What it is | License |
|---|---|---|
| [granitedb](https://github.com/relspeek-com/granitedb) | The database engine, an embeddable Go library | AGPL-3.0-only or commercial |
| [granitedb-indexes](https://github.com/relspeek-com/granitedb-indexes) | Row and index storage, a required dependency of granitedb | AGPL-3.0-only or commercial |
| [granitedb-server](https://github.com/relspeek-com/granitedb-server) | HTTP server exposing the GraniteDB API, and the graphical user interface | AGPL-3.0-only or commercial |

| | Open source license | Commercial license |
|---|---|---|
| License | GNU Affero General Public License v3.0 only (AGPL-3.0-only) | Relspeek Commercial License |
| Price | Free | Paid, on request |
| Obligation to share your source code | Yes, under the conditions of the AGPL | No |
| Embedding in closed-source / proprietary applications | Only if the AGPL conditions are met | Yes |
| Offering GraniteDB as a hosted / managed service | Yes, if you publish the source of your (modified) version under the AGPL | Yes, under the agreed terms |
| Warranty, indemnification, SLA | None | Can be part of the agreement |

## 1. Open source: AGPL-3.0-only

Unless you have a separate written agreement with Relspeek, each GraniteDB repository is
licensed to you under the terms of the GNU Affero General Public License, version 3 only.
The full text is in the `LICENSE` file of each repository.

In short (this summary is informative; the license text is what counts):

- You may use, study, modify and redistribute GraniteDB, including for commercial purposes.
- If you distribute GraniteDB, a modified version, or a program that includes it,
  you must do so under the AGPL-3.0 and provide the complete corresponding source code.
- If you **modify** GraniteDB and let users interact with it **over a network**
  (e.g. offer it as a service), you must offer those users the complete source code of
  your modified version under the AGPL-3.0 (AGPL section 13).

## 2. Commercial license

If the obligations of the AGPL do not suit you – for example, you want to embed the
granitedb library into a proprietary application, distribute modified versions without
publishing the source, or offer GraniteDB as a managed service without the AGPL
obligations – you can obtain a commercial license from Relspeek. One commercial license
can cover any combination of the three repositories.

See [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md) or contact us at **support@relspeek.eu**.

## 3. Support and services

Official paid support, consulting and SLA for GraniteDB are provided by Relspeek.
Support is available to users of both the AGPL and the commercial edition.
Contact: **support@relspeek.eu**.

## 4. Contributions

To keep the dual-licensing model possible, every contributor must sign the
[GraniteDB Contributor License Agreement](https://github.com/relspeek-com/granitedb/blob/main/CLA.md)
before a pull request can be merged. One signature covers all three repositories.
You keep the copyright to your contribution. See `CONTRIBUTING.md` in each repository.

## 5. Trademarks

"GraniteDB", "Relspeek" and the related logos are trademarks of Relspeek.
The AGPL does not grant any rights to use them. See [TRADEMARKS.md](TRADEMARKS.md).

## 6. Frequently asked questions

*The answers below describe how Relspeek interprets the AGPL for GraniteDB. They are
informative only and do not replace the license text or legal advice.*

**I import the granitedb Go module into my application. Does my application have to be AGPL?**
Yes, if you distribute the application or let users interact with it over a network.
Importing granitedb compiles it into your program, so the program as a whole is a work
based on GraniteDB and must be licensed under the AGPL-3.0 – or you need a commercial
license. This is the most common reason to obtain one.

**My application only talks to granitedb-server over HTTP. Does it have to be AGPL?**
No. An application that communicates with granitedb-server (modified or not) only through
its public HTTP API is a separate program, and Relspeek does not consider it a work based
on GraniteDB. If you modify granitedb-server itself and expose it to users over a network,
you must publish the source of your modified server under the AGPL.

**I run GraniteDB internally in my company without modifying it. Do I have to publish anything?**
No. Using an unmodified GraniteDB internally does not trigger the obligation to publish source code.

**I modified GraniteDB and run it only inside my company. Do I have to publish my changes?**
Only if users outside your organization interact with the modified version over a network,
or if you distribute it. When in doubt, contact us.

**Can I use the graphical user interface of granitedb-server with my own branding?**
Under the AGPL you may modify it, but the modified version must remain under the AGPL,
its source must be offered to its users, and it must not use the GraniteDB trademarks
(see [TRADEMARKS.md](TRADEMARKS.md)). White-label use without these obligations requires
a commercial license.

**Can I sell support or services for GraniteDB?**
The AGPL does not prohibit it. You may not, however, present yourself as the official
vendor or use the GraniteDB trademarks in a way that suggests endorsement by Relspeek.
