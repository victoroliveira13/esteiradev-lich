#!/bin/sh
# Sprints não arquivadas de um board do YouTrack, na ordem do board: [{"nome","periodo"}].
# Uso: youtrack-sprints.sh <url-base> <id-do-board>
#   ex.: youtrack-sprints.sh https://youtrack.exemplo.com 0-1
# Lê o token de YOUTRACK_TOKEN.
set -eu
curl -fsS -G -H "Authorization: Bearer ${YOUTRACK_TOKEN}" \
	--data-urlencode 'fields=name,start,finish,archived' \
	--data-urlencode '$top=500' \
	"$1/api/agiles/$2/sprints" |
	jq '["jan","fev","mar","abr","mai","jun","jul","ago","set","out","nov","dez"] as $m
		| (now | gmtime | .[0]) as $ano
		# o YouTrack grava início e fim à meia-noite UTC; a data é a do dia em UTC
		| def d: . / 1000 | gmtime;
		[.[] | select(.archived | not) | {
			nome: .name,
			periodo: (if .start and .finish then
				(.start | d) as $i | (.finish | d) as $f
				| (if $i[1] == $f[1] and $i[0] == $f[0] then "\($i[2])" else "\($i[2]) \($m[$i[1]])" end)
				+ " — \($f[2]) \($m[$f[1]])" + (if $f[0] == $ano then "" else " \($f[0])" end)
			else "" end)
		}]'
