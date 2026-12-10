# 6. LFS access comes from a per-repository link, never from knowing an oid

Status: accepted, 2026-12-09

LFS objects are stored once per Instance, and a Repository can read one only while a link row ties it to that
Repository. An upload of an object the Instance already holds still asks the client for the bytes and checks their hash:
oids are published in pointer files, so linking on the oid alone would let anyone who has seen one read a private
Repository's file. The cost is repeated uploads of the same bytes. The only links made without an upload copy them from
a Repository whose content the new one already receives: a fork or template at creation, and a pull request's head at
merge.
