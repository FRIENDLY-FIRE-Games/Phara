FROM postgres:17.12

RUN apt-get update \
    && apt-get install -y --no-install-recommends age awscli python3 \
    && rm -rf /var/lib/apt/lists/* \
    && install -d -m 0750 -o 10001 -g 10001 /var/lib/phara \
    && touch /var/lib/phara/.phara-volume

COPY deploy/backup.py /opt/phara/backup.py
ENV HOME=/tmp PHARA_DATA_DIR=/var/lib/phara
USER 10001:10001
ENTRYPOINT ["python3", "/opt/phara/backup.py"]
CMD ["status"]
