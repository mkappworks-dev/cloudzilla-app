# 7. AES-CBC assertions are decrypted only inside a signed SAML Response

Status: accepted, 2026-12-09

XML Encryption's CBC modes are open to chosen-ciphertext attacks, and a signature on the assertion can't be checked
until after decryption. So AES-GCM is always accepted, AES-CBC only when the whole `Response` is signed and verified
first, and RSA 1.5 and 3DES never, with no override. Dropping CBC altogether would shut out identity providers that
offer nothing else; an "allow unsigned CBC" switch would put the decryption oracle one checkbox away.
