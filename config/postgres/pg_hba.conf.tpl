# PostgreSQL — TLS obligatoire : uniquement hostssl (aucune connexion en clair)
local   all             all                                     trust
hostssl all             all             0.0.0.0/0               scram-sha-256
hostssl all             all             ::/0                    scram-sha-256
